# Before You Install AAM Backup 2.1.1

Read this page before you run the installer on a new main server. It tells you what to prepare. When you have all items in the checklist at the end, the install takes about 15 minutes.

"Main server" is the Windows server that has the files. "NAS" is the second computer that keeps the local copy. "Cloud" is the Google Cloud Storage bucket.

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

You need: a Google Cloud project with billing on, a bucket, a service account and a key file (JSON).

**Use AAM Cloud Setup.** Support runs the program AAM Cloud Setup with you, signed in as your Google account. It makes the project, the bucket (with versioning, lifecycle rules and soft delete off), the service account, the access on the bucket only and the key file, and it tests them. At the end it gives you the three values for the installer: bucket name, folder in the bucket and key file. What you do before the session: have a Google account (Gmail) for the firm, add a billing account in https://console.cloud.google.com/billing, and tell support the Gmail address. The sign-in page shows "Google hasn't verified this app": this is expected, press Advanced and then Go to AAM Cloud Setup. See `CLOUD_SETUP_TOOL.md`. If you use AAM Cloud Setup, you can skip A to E below.

**Fallback: the manual path.** Use A to E only if AAM Cloud Setup cannot be used. The screen names in the Google Cloud console can change. The steps below are the usual path.

**A. Make the bucket**

1. Open https://console.cloud.google.com and choose your project.
2. Open the menu, then Cloud Storage, then Buckets. Press Create.
3. Type a name (it must be unique in the world). Write it down: this is the "Cloud Bucket Name" in the installer.
4. Choose a region (a single region near you is enough). Set the storage class to Standard.
5. Keep "Enforce public access prevention" on. Choose "Uniform" access control.
6. Use the bucket for AAM Backup only. Press Create.

**B. Make the service account**

1. Open the menu, then IAM & Admin, then Service Accounts. Press Create Service Account.
2. Type a name, for example `aam-backup`. Press Create And Continue.
3. Do not give it any project role. Press Done.

**C. Give the service account access to the bucket only**

1. Go back to Cloud Storage, then Buckets. Open your bucket.
2. Open the tab Permissions. Press Grant Access.
3. In "New principals" type the email address of the service account.
4. In "Role" choose **Storage Object Admin**. Press Save.

Storage Object Admin on the bucket is the role that we tested. The smallest role that works is **not yet proven** (Proof 7). Do not use a smaller role unless support tells you. Do not give the service account a role on the whole project.

**D. Download the key file**

1. Open IAM & Admin, then Service Accounts. Click the service account.
2. Open the tab Keys. Press Add Key, then Create New Key. Choose JSON. Press Create.
3. The browser saves a `.json` file. This is the key file. Keep it safe. Copy it to the main server for the install.
4. If the console does not let you make a key, your Google organization blocks it by policy. Ask your Google administrator.

After the install, delete the key file from the main server. Setup saves the key in an encrypted form.

**E. Bucket settings (support does this)**

AAM Backup does not check these settings, and its key cannot read them. Support sets them with an administrator login, before the first cloud backup:

- Object versioning on.
- The lifecycle rules from `docs/gcs_lifecycle.json`.
- Soft delete off.

If versioning is off, a file that is removed or changed in the bucket cannot be brought back. Tell support before the first backup.

## 4. Email (alerts and reports)

AAM Backup sends alert emails and the weekly and monthly reports. The installer page "Email Server" has three choices.

**Gmail** (smtp.gmail.com, port 587)

1. Open your Google account. Open Security.
2. Turn on 2-Step Verification.
3. Search for "App passwords". Make an app password for "Mail". Google shows 16 letters. Write them down. Spaces do not matter.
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
| NAS User | `NAS-NAME\aambackup` (the NAS name, then the login name; the script prints it) |
| NAS Password | the password of the backup user |

Help in the installer: press the button **How To Prepare The NAS**. It shows four steps. Then press **Test NAS**.

If the NAS is a Windows PC, use the helper script. Setup copies it to `C:\Program Files\AAM Backup\tools\nas_prepare_windows.ps1`. It works on Windows Server 2008 R2 SP1, 2012, 2012 R2, 2016, 2019, 2022 and on Windows 7, 8.1, 10 and 11. It does not work on Windows Server 2003 or XP (no SMB2).

1. Copy the script to the NAS PC.
2. Right-click it and choose Run with PowerShell. Accept the administrator question.
3. Answer the questions:
   - **Login name.** The default is `aambackup`. The account is named "AAM Backup" (its Full Name), but the login name has no space, because a space causes quoting trouble in SMB logins. If you type a name, use 1 to 20 characters: letters, digits, dot, dash or underscore.
   - **Password.** You type it, twice (10 characters or more). There is no default. The script does not show, log or save it. Write it down in the checklist. You type it again in the installer.
   - **Share name** (default `aam_backup`) and **folder**. The folder must be new or empty. The script refuses a drive root and warns if the folder holds other data.
   - **IP address of the main server.** The firewall opens port 445 for this address only. Press Enter for LocalSubnet (every PC in the NAS network).
4. The script prints [OK] or [FAILED] for each step, with a fix line. It makes the user (the password never expires, so the backup does not stop), gives only that user Modify on the folder (Administrators and SYSTEM have Full control, nobody else), shares the folder for that user only, and adds one firewall rule (TCP 445, Private and Domain networks only, never Public).
5. If the network of the NAS is **Public**, the script says so and does not open the port. Change the network to Private, then run the script again.
6. If the script says SMB2 is off, turn it on as the fix line says. Never turn SMB1 on.
7. At the end the script prints the three values for the installer: `NAS Path` (`\\NAS-NAME\aam_backup`), `NAS User` (`NAS-NAME\aambackup`) and "NAS Password: the password you typed".

You can run the script again at any time. It keeps the share, makes nothing twice, and asks "Change the password? Y/N". It keeps a log next to the script (no passwords in it).

Setup does not make accounts on the NAS. You must do it by hand or with the script.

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
| 7 | Cloud bucket name | | |
| 8 | Folder inside the bucket (optional) | | |
| 9 | Service account has Storage Object Admin on the bucket | | |
| 10 | Key file (JSON) copied to the main server | | |
| 11 | Support has set versioning, lifecycle and soft delete on the bucket | | |
| 12 | Email service (Gmail, Microsoft 365 or other) and server name | | |
| 13 | Email account and app password (Gmail: 2-Step Verification on) | | |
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
