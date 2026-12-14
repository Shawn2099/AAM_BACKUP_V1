# Before You Install AAM Backup

Read this page before you run the installer on a new main server. It tells you what to prepare. When you have all items in the checklist at the end, the install takes about 15 minutes.

"Main server" is the Windows server that has the files. "NAS" is the second computer that keeps the local copy. "Cloud" is the cloud storage of the client in Google Cloud Storage.

## What the client must give, and which accounts are needed

On site there is no AI help and no searching. Everything below must be ready, or the visit will stop. Support has the AAM Support Kit (START HERE.html in the kit has the same list, the steps in order and the problem tables).

**The client gives only this:**

| The client gives | Notes |
|---|---|
| A Google account (Gmail) **with a card added**, and the client's **phone nearby** | Google sends sign-in codes to the phone. The card (or UPI autopay in India) is for Google billing. The client may give support the Gmail and password: support signs in in a private window, and the client changes the password afterwards. |
| Optional: a second Gmail that only sends the alerts | Recommended. When the owner of a Gmail changes the Google password, Google cancels its app passwords and the alerts stop. A separate sender Gmail is not touched. Its owner's phone gets its Google codes. |
| Windows administrator login on the **main server** | |
| Administrator login on the **NAS PC** | Only if there is a NAS. |
| The **source folder** path | For example `D:\`. It must exist on the main server. |
| The **IP address of the main server** | Only with a NAS. The NAS file opens port 445 for that address only. |
| The **alert e-mail recipients** | At least one address (add the support address). Optional: report recipients. |

Also decide on site, and write down off the server: the firm name; the dashboard Admin password (10 characters or more); an optional User password; the NAS backup user name and password (10 characters or more).

The network must allow: the main server reaches the NAS on TCP port 445; the main server reaches the internet on port 443 (Google Cloud) and 587 (smtp.gmail.com); port 8443 on the main server is free (or another port is chosen in the installer).

**Accounts and things that get CREATED**

| What is created | By what | Where |
|---|---|---|
| Google Cloud project, cloud storage (Google calls it a bucket), service account `aam-backup` and its key file | AAM Cloud Setup | The client's Google account. The key file is on the PC where the tool ran. |
| App password (16 letters) for the alert e-mails | The Gmail owner, guided by AAM Cloud Setup | The Gmail that sends the alerts |
| NAS local backup user (default `aambackup`) and the shared folder `aam_backup`; the NAS file checks that the network is not Public and adds one Windows Firewall rule (TCP 445, only for the main server, Private and Domain networks) | The NAS file for that Windows (`NAS - ... .cmd`) | The NAS PC |
| AAM dashboard **Admin** login, and the optional **User** login | The installer | The main server |

The installer also makes, without any login from the client: the Windows service AAM Backup (it runs as Local System, so no Windows account is made), a watchdog task, a Windows Firewall rule for the dashboard port on the main server, the dashboard's own certificate and the encrypted store for the passwords. Nothing else is created.

## 1. The main server

- Windows Server 2016, Windows 10 or Windows 11, 64-bit. Install all Windows updates first.
- You must be able to run the installer as administrator.
- The server must be on at night. A backup runs only in the night window (default 23:00 to 06:00). If the server is off at 23:00, that night has no backup.
- The time zone is India. Windows Time keeps the clock right.
- Setup needs no download, no Python and no .NET. All files are in the one setup file.
- The dashboard uses port 8443 (you can choose another port, 1024 to 65535). Setup adds the firewall rule. Do not open this port to the internet.

## 2. The source folder

AAM Backup copies one source folder (or a whole drive). The installer asks you to choose one of two layouts on the page "Source Layout":

| Layout | What AAM Backup copies | Use it when |
|---|---|---|
| Year folders only (FY 26-27, FY 27-28, ...) | Only the folders in the root of the source that are named like a financial year (April to March). Other folders are not backed up and AAM Backup does not warn you. | The work is saved in year folders. |
| The whole folder or drive | Every file in the source folder. | There are no year folders. |

Rules for year folders:

- Good names: `FY26-27`, `FY 26-27`, `FY_26_27`, `FY2026-27`. The second year must be the first year plus one.
- Bad names: `FY26-27 old`, `FY26-27 (copy)`, `2026-27`. AAM Backup does not see them.
- Use one folder for each year. Two folders for one year stop the backup of that year (AAM-FY-06).
- Save all work inside the year folders. A file outside the year folders is not backed up.
- After 1 April the old year gets a last backup and is then closed. Staff must save new work in the new year folder.

The layout is a fixed fact of the install. Settings does not change it. If you choose the wrong layout, ask support.

## 3. Google Cloud (the cloud copy)

You need: a Google Cloud project with billing on, a cloud storage, a service account and a key file (JSON).

**Use AAM Cloud Setup.** Support runs the program AAM Cloud Setup, on the main server or on their own Windows PC (it needs Google Chrome or Microsoft Edge), signed in as the client's Google account in a private window. It makes the project, the cloud storage (with versioning, lifecycle rules and soft delete off), the service account, the access on the cloud storage only, the key file and a delete protection on the project, and it tests them. Before it changes anything it checks the Google account: if the Google Cloud Terms of Service are not accepted, or there is no billing account, or the billing account is closed, it opens the exact Google page by itself and says in one line what to click. At the end it saves the key file and `AAM Cloud values.txt` in the kit folder. The installer fills its boxes from that file (cloud storage name, folder inside the cloud storage, key file and the e-mail values): you do not type them. It can also make the Gmail app password for the alert e-mails (section 4). What you do before the session: have the Google account (Gmail), the card, and the phone for Google codes. The sign-in page asks to allow "Google Cloud SDK" (Google's own tool, which the kit carries): press Allow. Later visits use the same program for people, a new key, a check and a budget alert. See `CLOUD_SETUP_TOOL.md`. If you use AAM Cloud Setup, you can skip A to E below.

**Fallback: the manual path.** Use A to E only if AAM Cloud Setup cannot be used. The screen names in the Google Cloud console can change. The steps below are the usual path.

**A. Make the cloud storage** (Google calls it a bucket)

1. Open https://console.cloud.google.com and choose your project.
2. Open the menu, then Cloud Storage, then Buckets (Google's name for a cloud storage). Press Create.
3. Type a name (it must be unique in the world). Write it down: this is the "Cloud Storage Name" in the installer.
4. Choose a region (a single region near you is enough). Set the storage class to Standard.
5. Keep "Enforce public access prevention" on. Choose "Uniform" access control.
6. Use the cloud storage for AAM Backup only. Press Create.

**B. Make the service account**

1. Open the menu, then IAM & Admin, then Service Accounts. Press Create Service Account.
2. Type a name, for example `aam-backup`. Press Create And Continue.
3. Do not give it any project role. Press Done.

**C. Give the service account access to the cloud storage only**

1. Go back to Cloud Storage, then Buckets. Open your cloud storage.
2. Open the tab Permissions. Press Grant Access.
3. In "New principals" type the email address of the service account.
4. In "Role" choose **Storage Object Admin**. Press Save.

Storage Object Admin on the cloud storage is the role that we tested. The smallest role that works is **not yet proven** (Proof 7). Do not use a smaller role unless support tells you. Do not give the service account a role on the whole project.

**D. Download the key file**

1. Open IAM & Admin, then Service Accounts. Click the service account.
2. Open the tab Keys. Press Add Key, then Create New Key. Choose JSON. Press Create.
3. The browser saves a `.json` file. This is the key file. Keep it safe. Copy it to the main server for the install.
4. If the console does not let you make a key, your Google organization blocks it by policy. Ask your Google administrator.

After the install, delete the key file from the main server. Setup saves the key in an encrypted form. After the install, delete `AAM NAS values.txt`, `AAM Cloud values.txt`, the key file, the setup summary (`<firm>-aam-setup-summary.txt`), `NAS Prepare.log`, `AAM Cloud people.txt` and `AAM Cloud Setup.log` from the kit folder (on the server and on the pen drive), and clear the clipboard. `CLEAN UP.cmd` in the kit folder does this after a Y/N question. It also cancels a Google sign-in that a Cloud Setup window closed with X left on the PC, and removes the Google tools that AAM Cloud Setup unpacked. An old values file must not reach the next client. Keep the one backup copy of the key file in the folder `AAM Keys (keep safe)` on the support pen drive, OUTSIDE the kit folder: CLEAN UP.cmd never touches that folder.

**E. Cloud storage settings (support does this)**

AAM Backup does not check these settings, and its key cannot read them. Support sets them with an administrator login, before the first cloud backup:

- Object versioning on.
- The lifecycle rules from `docs/gcs_lifecycle.json`.
- Soft delete off.

If versioning is off, a file that is removed or changed in the cloud storage cannot be brought back. Tell support before the first backup.

## 4. Email (alerts and reports)

AAM Backup sends alert emails and the weekly and monthly reports. The installer page "Email Server" has three choices.

**Gmail** (smtp.gmail.com, port 587)

AAM Cloud Setup can do this for you (its last step, optional, default yes): it opens the Google pages, tells you what to click, takes the 16 letters, sends a test e-mail and shows Passed or Failed. It does not save the password: you type it in the installer (the tool can copy it to the clipboard). Without the tool:

1. Choose the sender. A **separate sender Gmail** is recommended: when the owner of a Gmail changes the Google password, Google cancels its app passwords and the alerts stop; a sender Gmail that only AAM Backup uses is not touched.
2. Open https://myaccount.google.com/signinoptions/two-step-verification and turn on 2-Step Verification. The code goes to the phone of the owner of that Gmail.
3. Open https://myaccount.google.com/apppasswords. Name it "AAM Backup" and press Create. Google shows 16 letters. Copy them. Spaces do not matter.
4. In the installer, use the Gmail address as "Email Account" and the 16 letters as "App Password". Do not use the normal account password.
5. If the password of the Gmail account changes later, make a new app password and type it in Settings (Email Password).

**Microsoft 365** (smtp.office365.com). Choose "Microsoft 365" in the installer. Use the mailbox address and its password. The mailbox must be allowed to send by SMTP. Ask your IT person. Tell us if "Send Test Email" fails.

**Other email server.** Choose "Other email server". Type the server name and the port. Port 587 uses STARTTLS. Port 465 is also possible.

Use a mailbox that you own and watch. Use the "Send Test Email" button in the installer. If the test fails, the error text tells you what to do.

## 5. NAS (optional, a second computer for the local copy)

If you do not use a NAS, leave the NAS page empty. AAM Backup then makes the cloud copy only.

What the NAS needs:

- One backup user on the NAS. Not an administrator. A strong password that does not expire.
- One shared folder, new and empty, for example `aam_backup`. Give **only this user** Modify (Read, Write, Delete) on the share and on the folder.
- The main server must reach the NAS on the network (TCP port 445).
- Free space for your data and for old versions (AAM Backup keeps old versions of changed and deleted files for 90 days by default). AAM Backup does not start a NAS backup when the NAS has too little free space (AAM-DST-11).

What you type in the installer (page "NAS (Optional)"):

| Field | Example |
|---|---|
| NAS Path | `\\NAS-NAME\aam_backup` (not the main server) |
| NAS User | `NAS-NAME\aambackup` (the NAS name, then the login name; the NAS file prints it) |
| NAS Password | the password of the backup user |

Help in the installer: press the button **How To Prepare The NAS**. It shows four steps. Then press **Test NAS**.

If the NAS is a Windows PC, use the helpers in the AAM Support Kit: the folder `NAS` has four plain batch files (no PowerShell needed), one for each Windows family. Run one, on the NAS PC. Setup also copies the same folder to `C:\Program Files\AAM Backup\tools\nas`. To see the Windows version, press the Windows key and R, type `winver`, press Enter.

| Windows on the NAS PC | File to run |
|---|---|
| Windows Server 2008 or 2008 R2 | `NAS - Windows Server 2008 and 2008 R2.cmd` |
| Windows Server 2012, 2012 R2, 2016, 2019 or 2022 | `NAS - Windows Server 2012 to 2022.cmd` |
| Windows 7, 8 or 8.1 (not a server) | `NAS - Windows 7 and 8.cmd` |
| Windows 10 or 11 (not a server) | `NAS - Windows 10 and 11.cmd` |

1. Copy the whole `NAS` folder to the NAS PC (for example to its Desktop), or put it on a pen drive. Run it from the PC's own disk or the pen drive, never from a network share or a mapped network drive: the file stops with "Copy the NAS folder to this PC's disk or a pen drive, then run it from there." If the path of the folder has a `!` in it, the file stops: move the kit to a folder without `!` in its name. Do not run `nas_common.cmd` by itself.
2. Right-click the right file and choose Run as administrator. A wrong file stops before it changes anything and names the right file.
3. Answer the questions: the backup user name (default `aambackup`), the share name, the folder to share, and the IP address of the main server. Windows asks for the password and hides it (10 characters or more). The file makes or updates the user, shares the folder, checks that the network is not Public and opens TCP 445 for the main server only. It does not save the password.
4. At the end the file says `Done.`, shows the NAS values and saves them in `AAM NAS values.txt` next to itself (no password in it). Bring that file back into the `NAS` folder of the kit on the main server: drag it with the mouse. Do not use Copy and Paste while AAM Cloud Setup waits with the app password on the clipboard: Copy replaces it. The installer fills the NAS boxes from it. You type only the NAS Password.

Windows XP and Server 2003 are not supported. A domain controller cannot be the NAS.

You can run the file again at any time. It makes nothing twice. When the user exists, it asks "The user aambackup exists. Change the password? [Y/N, default N]". It keeps a log next to the files (`NAS Prepare.log`, no passwords in it). It never turns on SMB1. Windows 7, Windows 8 and Windows Server 2008 get no more security updates from Microsoft: use a newer Windows for the NAS if you can.

Setup does not make accounts on the NAS. You must do it by hand or with these files.

Optional: Wake-on-LAN (the NAS is turned on for the backup) and "Shut The NAS Down After Its Backup". These need the MAC address of the NAS and the broadcast address. They are optional and are **not yet proven on real hardware** by us. Leave them off if you are not sure.

## 6. Who gets the emails

The installer page "Email Recipients" has two lists. Use one email address on each line.

| List | Gets | Who to put in |
|---|---|---|
| Alerts Go To | Problem emails (ACTION, WARNING, INFO) and the Fixed emails | The person who can act on a problem. Add the support address too. |
| Reports Go To (Optional) | The weekly report (Monday morning) and the monthly report | The partners or managers who want to read the reports. |

You must type at least one address in one of the lists. You can change both lists in Settings, in the section Email. In Settings you can also set "Support Recipients": they get an email when the AAM Backup service itself stops.

## 7. The dashboard logins

The installer page "Dashboard Logins" asks for the **Admin**.

- Admin Name: the default is `Admin`.
- Admin Password: 10 characters or more. It can not be the same as the Admin Name.
- The Admin can see everything, change Settings, add users, use Restore and read the Audit Trail.

The next page, "Dashboard User (Optional)", makes a second login with the name `User`. It has its own password (10 characters or more, different from the Admin password). A User sees the Dashboard, Backup History and Reports, can press Run Backup Now and Verify Now, and can make decisions. A User cannot change Settings, add users or restore files. You can add more Users later on the Users page.

Write down both passwords. Keep them off the main server (for example on a pen drive). The saved passwords on the server cannot be read on another computer. If you lose the Admin password, ask support: they can set a new one with `aam set-password admin`.

## 8. Checklist: fill it in before you install

| # | Item | Your answer | Done |
|---|---|---|---|
| 1 | Main server: Windows updates installed, administrator login ready | | |
| 2 | Server stays on at night (23:00 to 06:00) | | |
| 3 | Source folder or drive (for example `D:\`) | | |
| 4 | Source layout: year folders only, or the whole folder | | |
| 5 | Year folders named correctly (`FY26-27`), one folder for each year | | |
| 6 | Firm name (for emails and reports) | | |
| 7 | Cloud storage name | | |
| 8 | Folder inside the cloud storage (optional) | | |
| 9 | Service account has Storage Object Admin on the cloud storage | | |
| 10 | Key file (JSON) copied to the main server | | |
| 11 | Support has set versioning, lifecycle and soft delete on the cloud storage | | |
| 12 | Email service (Gmail, Microsoft 365 or other) and server name | | |
| 13 | Email account and app password (Gmail: 2-Step Verification on; Cloud Setup can make and test it) | | |
| 14 | Alert email addresses (include the support address) | | |
| 15 | Report email addresses | | |
| 16 | Admin name and password (10 characters or more), written down off the server | | |
| 17 | User password (optional) | | |
| 18 | Dashboard port (default 8443) is free | | |
| 19 | Cloud backup start time, time limit (default 23:00, 7 hours) | | |
| 20 | NAS backup start time, time limit (default 23:00, 3 hours) | | |
| 21 | NAS path, NAS user and NAS password (or: no NAS) | | |
| 22 | NAS backup user has Modify on the share, and the folder is empty | | |
| 23 | NAS free space is more than the data and the old versions | | |
| 24 | Wake-on-LAN: NAS MAC address and broadcast address (or: not used) | | |
| 25 | Proxy for the internet (or: none) | | |
