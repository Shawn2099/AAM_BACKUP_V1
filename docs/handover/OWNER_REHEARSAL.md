# Owner Rehearsal: Before Your First Client Visit

Do this once, at home or in the office, before the first client. It runs the whole site visit with a spare Google account and spare PCs, so that nothing on site is seen for the first time. It takes about 3 hours.

How to use this page: print it. Do the steps in order. Tick each box. Each step has a **PASS when you see** line with the exact text of the screen. If the screen shows something else, do the **If not** line, or find the text on the card "If something goes wrong on site" (SITE_PROBLEM_CARD.html in the kit's Docs folder), then do the step again. Do not take the kit to a client until every box is ticked. The texts of our programs on this page are copied from the code; texts of Google and Windows (for example "Windows protected your PC" or the Google Cloud SDK sign-in page) can change a little when Google or Microsoft change their pages.

You need:

- a spare Gmail (not a client's), with a card added for Google billing, and its phone nearby;
- a spare Gmail for sending alerts (optional; the spare Gmail above can send too);
- the dev PC (this repository, Go, Inno Setup) with internet (the first kit build downloads gcloud, about 107 MB);
- a spare Windows 10 or 11 PC, or a Windows Server 2016 or newer: it plays the **main server**. It needs Chrome or Edge and about 1 GB free for the kit. **Use a Windows Server 2016 if you can** (most client servers are 2016): only a real 2016 proves that Google's gcloud (its Python 3.14) starts there. If the PC has long paths turned off (the default on Server 2016), that is good too: it proves the Google tools unpack within the 260-character limit;
- a second spare Gmail (optional): it plays a client's employee who may see the backups (People).
- a second spare PC: it plays the **NAS**. An old Windows (7, 8 or Server 2008) is best, because client NAS PCs are often old;
- a pen drive;
- a test folder with a few files on the spare main server, for example `C:\RehearsalData`.

Write down here: kit version ________ , gcloud version ________ , date ________ .

## Step 1. Build the kit, then run 0 - CHECK THIS KIT

There is no Google set-up of ours to do first: AAM Cloud Setup signs in with Google's own tool gcloud, which is in the kit (P309).

- [ ] On the dev PC, in PowerShell in the repository folder: `.\tools\build.ps1 -Version 2.1.2 -Installer` (skip it if `dist\AAMBackupSetup-2.1.2.exe` is already built from the current commit).
- [ ] `.\tools\support_kit\build_kit.ps1 -Version 2.1.2` (never with `-TestGcloudDir` for a real kit). The first build downloads gcloud once.
- [ ] Put the zip on the spare main server the way you will take it to a client (pen drive, or a shared Google Drive and download). Extract it to a short path, for example `C:\AAMKit`.
- [ ] First a test of the Unblock check: right-click the zip, Extract All, WITHOUT Unblock. Double-click `0 - CHECK THIS KIT.cmd` in the extracted folder. If the zip came from the internet or Google Drive, it must say `[MARKED]` and the fix `Delete this kit folder. Right-click the zip file, Properties, tick Unblock at the bottom, OK.` (A zip copied only from a pen drive has no mark: then it says `[OK] The files are not marked as downloaded from the internet.`) Delete that folder.
- [ ] Right-click the zip, Properties, tick **Unblock**, OK. Extract All. Double-click `0 - CHECK THIS KIT.cmd`.

**PASS when you see:** in the build output `gcloud zip: OK (... is the pinned gcloud 595.0.0, SHA256 checked)`, `Google tools ready (gcloud 595.0.0 in ...)`, `gcloud start: OK (gcloud version says 595.0.0 ...)`, `The Google tools are removed from ...`, then `Zip:` and `Kit:`; in the check window `[OK] Every file matches SHA256SUMS.txt`, `[OK] Cloud Setup check: the gcloud zip is Google's gcloud 595.0.0, unchanged.` and at the end `KIT IS READY`.

**If not:** the download fails: check the internet of the dev PC, or give the zip with `-GcloudZip <file>` (the SHA256 must be the one in `tools\cloudsetup\gcloud.pin`). `SITE_PROBLEM_CARD.md is not what the sources make`: run `.\tools\support_kit\make_problem_card.ps1`, commit the card, build again. `The path of the kit folder is longer than 150 characters`: extract to `C:\AAMKit`. `NOT READY` in the check: do its numbered fixes.

## Step 2. AAM Cloud Setup with the spare Gmail, through to READY

On the spare main server, in the extracted kit folder.

- [ ] Double-click `1 - Run AAM Cloud Setup.cmd`. If Windows shows "Windows protected your PC", write it down, press More info, Run anyway.
- [ ] The first time on this PC the tool says `Preparing Google tools (one time, about 1-3 minutes)... N%`, then `Google tools ready (gcloud 595.0.0 in ...)`. Write down how long it took (with the antivirus of this PC): ________ . A second run says `Google tools: ready in ...` at once.
- [ ] A private window (Chrome Incognito or Edge InPrivate) opens on the Google sign-in. Sign in with the spare Gmail. A code goes to its phone.
- [ ] Google asks to allow **Google Cloud SDK**: press Allow (tick every box if Google shows boxes). The page says that you are signed in. Write down the exact Google texts of these pages.
- [ ] The tool says `Signed in as <the spare Gmail>.` and shows the menu. Choose `1` (Set up a new client). If the account is new, it opens the Terms of Service or the billing page and says what to click: do it, press Enter.
- [ ] `Firm name (the client's firm)`: type `Rehearsal Test`. Press Enter for every other answer.
- [ ] The tool prints `Plan:`, then `Start now? (yes or no)`: press Enter. Every step says `Passed`; the key check says `list: Passed`, `write: Passed`, `read: Passed`, `delete: Passed`; the delete protection says `Passed (set: nobody can delete the project by mistake)`.
- [ ] `Set up the e-mail account now? (yes or no)`: Enter. Choose the sender. Turn on 2-Step Verification if asked. On the App passwords page name it `AAM Backup`, press Create, copy the 16 letters, paste them into the tool (nothing shows).
- [ ] `Send the test e-mail to which address?`: Enter (or type your own address).
- [ ] `Copy the app password to the clipboard, to paste it in the installer? (yes or no)`: Enter. Do not copy anything else until the installer has the app password (step 4).
- [ ] The tool prints the values and asks `Add people who may see or manage the backups now? (yes or no)`: press Enter (no). You do People in step 5.
- [ ] Then `The app password is on the clipboard. Run the installer (3 - Install AAM Backup.cmd) and paste it with Ctrl+V on the Email Account page.` and `Press C and Enter to copy the app password again. Press Enter when it is pasted in the installer.` The tool now waits. Do NOT press Enter and do NOT close this window. Do step 3 and step 4 first. If something else was copied in between, press C and Enter here: the app password is on the clipboard again (`The app password is on the clipboard again.`).

**PASS when you see:** `READY. Type these values in the AAM Backup installer:`; `The installer fills its boxes from: <kit folder>\AAM Cloud values.txt (no secrets in it)`; in the e-mail step `Passed. Look in the inbox of <address> (and in Spam) for "AAM Cloud Setup test email".` AND that e-mail is in the inbox (look in Spam too); `Copied, with the marks that keep it out of the clipboard history and the cloud clipboard.` The kit folder now has `rehearsal-test-aam-key.json` (or similar), `AAM Cloud values.txt` and the setup summary. `AAM Cloud values.txt` starts with `AAM Cloud values (made <date> on <PC>)` and has no password.

**If not:** `NOT READY.`: read the Fix: line above it, then run the tool again with the same answers. Other texts: card, section 1. The window closed before step 4: the app password is gone (the tool keeps it in memory only). In the installer, type the 16 letters of the app password, or make a new app password.

## Step 3. The NAS: the admin test on the dev PC, then the real NAS file on a spare PC

The Cloud Setup window on the spare main server still waits (step 2). Leave it open.

- [ ] On the dev PC: open PowerShell **as administrator** in the repository folder. Run `powershell -NoProfile -ExecutionPolicy Bypass -File tools\nas_prepare_test.ps1`.
- [ ] On the spare main server: `ipconfig`. Write down its IPv4 address: ________ .
- [ ] Copy the kit's `NAS` folder to the NAS PC's own disk (or run it from the pen drive). Press Windows key + R, type `winver`: choose the file for that Windows (`README - Which file do I run.txt`).
- [ ] Right-click that file, Run as administrator. Answers: `Login name of the backup user [aambackup]`: Enter; `Name of the shared folder [aam_backup]`: Enter; `Folder to share (for example D:\aam_backup)`: `C:\aam_backup` (or a folder on D:); `IP address of the main server [LocalSubnet]`: the address above; `Will AAM Backup turn this NAS on by itself?`: Y; `Will AAM Backup shut this NAS down after its backup?`: Y. Windows asks for the password twice: choose one, write it down.
- [ ] Bring `AAM NAS values.txt` from next to the NAS file into the `NAS` folder of the kit on the spare main server. **Drag it with the mouse** (pen drive window to the kit's `NAS` folder). Do NOT use Copy and Paste (Ctrl+C, Ctrl+V or right-click Copy): that replaces the app password on the clipboard.

**PASS when you see:** on the dev PC `Result: <n> passed, 0 failed, 0 skipped.` (as administrator nothing is skipped); on the NAS PC only `[OK]` and `[NOTE]` lines, then `Done.`, then `=== Type these in the AAM Backup installer ===`, and `AAM NAS values.txt` next to the file with the first line `AAM NAS values (made <date> on <NAS PC>)`.

**If not:** a `[FAILED]` line: do its `Fix:` line (all of them are on the card, section 2) and run the same file again. `Not finished: <n> step(s) failed.`: the same.

## Step 4. The installer on the spare main server, auto-filled, all tests green

- [ ] Double-click `3 - Install AAM Backup.cmd`. Allow the administrator question. Write down if SmartScreen or another warning shows.
- [ ] Page Firm And Cloud: `Filled from (check each page):` names both values files, each with its title line (made date on PC).
- [ ] Source Folder: choose `C:\RehearsalData`. Every other box of Firm And Cloud, Cloud Key, Email Server, Email Account and NAS (Optional) is already filled: check each one against the values files.
- [ ] Cloud Key: press **Test Cloud**.
- [ ] Email Account: App Password: press Ctrl+V. Email Recipients: press **Send Test Email**. Look in the inbox for "AAM Backup test email".
- [ ] Dashboard Logins: type an Admin name and a password (10 characters or more, twice). Write it down.
- [ ] NAS (Optional): type the NAS password of step 3. Press **Test NAS**.
- [ ] NAS Wake-Up (Optional): shut down the NAS PC (Start, Shut down), wait one minute, press **Test Wake-Up**.
- [ ] Still on NAS Wake-Up: tick `Shut Down The NAS Now To Do This Test (make sure that no one uses it)`, press **Test Shutdown**, answer Yes to the warning. Then turn on the NAS PC again (press its power button, or Test Wake-Up).
- [ ] Checks Before Install: wait for the result. Install.
- [ ] Go back to the Cloud Setup window of step 2 and press Enter: it says `The clipboard is cleared.` The menu shows again.

**PASS when you see:** under Test Cloud `Passed. The key file is good. AAM Backup found the cloud storage. AAM Backup wrote and deleted a test file.`; under Send Test Email `Passed. SENT to 1 email address.` (or the number of addresses) and the e-mail arrived; under Test NAS `Passed. Login accepted. Test file written and removed.`; under Test Wake-Up `Passed. The NAS woke up after <n> seconds.`; under Test Shutdown `Passed. The NAS turned off after <n> seconds.`; on Checks Before Install `All checks passed. Press Next to continue.` (or `Nothing stops the install.` with warnings that say what to do); on the last page `AAM Backup is installed and runs.`

**If not:** Ctrl+V pastes nothing in App Password: type the 16 letters if the Google App passwords page is still open; if it is closed, make a new app password at https://myaccount.google.com/apppasswords in the private window and type it. Then still press Enter in Cloud Setup. Every `Failed.` text with its fix is on the card, section 3. `Filled from` is missing a file: the file is not in the kit folder (cloud) or not in its `NAS` folder (NAS). Wake-Up fails: Wake-on-LAN in the BIOS and the network card of the NAS (the NAS file printed the steps). Shutdown fails: run the NAS file again and answer Y to the shutdown question.

## Step 5. People, backup key, check and repair, budget (the later-visit choices)

Still in AAM Cloud Setup, from the menu. Each choice finds the rehearsal project and cloud storage by itself.

- [ ] `2` People: the list shows the spare Gmail first (you, the owner) and the service account. Choose `1` (Add viewers), type the second spare Gmail, then press Enter on an empty line. Then choose `2` (Add admins) with the same address, then `1` again (back to viewer). The list is saved in `AAM Cloud people.txt` in the kit folder.
- [ ] Sign in with the SECOND spare Gmail in another private window and open the link of `AAM Cloud people.txt` (`https://console.cloud.google.com/storage/browser/<name>`). As a viewer it must see the folders and files, and must NOT be able to delete a file.
- [ ] People: add an address that has no Google account (for example a made-up address at your own domain). Write down what Google answers. Then `4` (Back to the main menu).
- [ ] `3` Backup key: `1` test the key file (press Enter for the key file it offers), `2` list the keys, then `3` make a new key and remove the old ones: answer yes. Then `4` (Back to the main menu).
- [ ] AAM Backup still has the OLD key, and the old key does not work now. Give AAM Backup the NEW key: open the dashboard (step 6 says how), log in as Admin, Settings, Cloud, Google Cloud Key, **Upload Key**, choose the new key file in the kit folder.
- [ ] `4` Check and repair: read every line. Then in the Google console change one setting by hand (for example turn soft delete on), run `4` again, choose `1` Repair, run `4` again.
- [ ] `5` Budget alert: type `500`. Run `5` again: it says the budget is already there; type `600`.
- [ ] `6` Sign out and clean up.
- [ ] The closed-window test (P311): start `1 - Run AAM Cloud Setup.cmd` again, sign in, and at the menu close the black window with its X (not `6`). Press Windows key + R, type `%TEMP%`, Enter: look for a folder `aam-gcloud-...`. Write down if there is one. Then double-click `CLEAN UP.cmd` later in step 7 (it cancels and deletes such a folder).

**PASS when you see:** People: `<gmail>: is now viewer.` / `<gmail>: is now admin.`; `Saved: <kit folder>\AAM Cloud people.txt`; the viewer sees the files in the console and gets a refusal on delete. Key: `The key works: AAM Backup can write, read and delete in <name>.`, then `Done: the new key works and <n> old key(s) are removed.`; in the dashboard `AAM Backup saved the key for <service account>.` Check: every line `OK`, a line `Space used: ...` and `Rough cost: about US$... a month for the storage.`; after the change by hand one line says `DIFFERENT`, Repair ends with `Repair done.`, and the next check is all `OK` again. Budget: `Budget saved: 500 INR a month for the project <id>. Alerts at 50%, 90% and 100%.` (your currency), then `The budget "AAM Backup <id>" is already there: 500 INR a month.`. Sign out: `Signed out: the sign-in is cancelled at Google.` and `The gcloud settings folder is deleted. Nothing of the sign-in stays on this PC.`

**If not:** the viewer cannot open the cloud storage page in the console: write down the Google text and tell development (the roles are in CLOUD_SETUP_TOOL.md, section 2). The new key test fails: the old keys stay; wait one minute and test again (`1`). The budget fails: write down the text (the Billing Budget API may need some minutes after it is turned on: run `5` again). The key upload in the dashboard fails: read its message and upload again; until it works, the cloud backups fail, because the old key is removed.

## Step 6. The first backup and the dashboard

- [ ] The browser opens the dashboard. It warns about the certificate: press Advanced, then continue. Log in as Admin.
- [ ] On the Dashboard press **Run Backup Now** on the NAS card and on the Cloud card. Wait until both end.
- [ ] Open Backup History.
- [ ] On the Dashboard, Reports card: click **Open Cloud Storage In Google**. A new tab opens the Google Cloud console. Sign in with the spare Gmail if asked, open the cloud storage (Google lists it under Buckets) and its FY folder.
- [ ] On the NAS PC: open `C:\aam_backup` (the folder of step 3). If you ticked the shutdown, the NAS turns off after its backup: that is right.

**PASS when you see:** in Backup History each new backup row says `Safe`; the Dashboard says `Your files are safe in 2 places` and `You do not need to do anything.`; the Google console tab shows the files of `C:\RehearsalData`; the NAS folder has the same files.

**If not:** a red card on the Dashboard: do the steps on the card (DAILY_USE_AND_PROBLEMS.html). The link is missing: no cloud storage is set in Settings.

## Step 7. Uninstall, CLEAN UP, delete the Google test project

- [ ] On the spare main server: Settings, Apps (or Control Panel, Programs), AAM Backup, Uninstall. The uninstall keeps the data folder `C:\ProgramData\AAM` on purpose. For the rehearsal only, delete that folder by hand.
- [ ] In the kit folder: double-click `CLEAN UP.cmd`. At `Delete these files now? (Y/N):` type Y.
- [ ] Double-click `0 - CHECK THIS KIT.cmd` again.
- [ ] On the NAS PC (spare only), in a Command Prompt as administrator: `net share aam_backup /delete`, `net user aambackup /delete`, `netsh advfirewall firewall delete rule name="AAM Backup NAS SMB-In"`, and if you answered Y to the shutdown: `netsh advfirewall firewall delete rule name="AAM Backup NAS Shutdown RPC-EP-In"` and `netsh advfirewall firewall delete rule name="AAM Backup NAS Shutdown RPC-In"`. Delete `C:\aam_backup` and the NAS folder copy.
- [ ] Google (CLOUD_SETUP_TOOL.md, section 9): run AAM Cloud Setup, sign in with the spare Gmail, choose `4`, then `2` (Remove the delete protection), type the project ID; then `6`. In the Google Cloud console of the spare Gmail open IAM and Admin, Settings, press **Shut down** for the project "AAM Backup Rehearsal Test". Delete the app password at https://myaccount.google.com/apppasswords. Open https://myaccount.google.com/permissions: Google Cloud SDK must not be in the list (the tool signed out).
- [ ] Delete the key file copy in `AAM Keys (keep safe)` on the pen drive, if you made one for the rehearsal.

**PASS when you see:** the service AAM Backup is gone from Services; CLEAN UP says `Deleted:` for each file, then `The clipboard is cleared.`, for the closed-window test of step 5 `An earlier run left ...` (or `No sign-in of AAM Cloud Setup is left on this PC.` when the window cleaned up itself), `The Google tools are removed from ...` and `Done.`; no `aam-gcloud-...` folder is left in `%TEMP%`; the check says `KIT IS READY` again; the Google project list shows no "AAM Backup Rehearsal Test" (Google keeps it 30 days as "pending deletion", then removes it).

**If not:** CLEAN UP says `NOT deleted:`: close the programs that use the file, run it again. The check says `LEFTOVER`: run CLEAN UP.cmd again.

## Done

- [ ] Every box above is ticked. Keep this page with the kit. Write down what was different from this page and tell development, so the page and the programs agree.

What only this rehearsal can prove: the time to prepare the Google tools with the antivirus of a real server, and the folder it uses there; the real Google sign-in through gcloud in the private window, Google's pages and texts, and the sign-out at Google; the viewer role in the real console; the delete protection, the budget and the key change at Google; the app password and the test e-mails; the NAS file as administrator on a real (old) Windows; Wake-on-LAN and remote shutdown on real hardware; SmartScreen and the "downloaded from the internet" mark on the real zip; certutil on the Windows you use.
