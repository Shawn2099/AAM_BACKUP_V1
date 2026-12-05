# Screen specifications (2.1.1)

Made by `tools/specs.py`. Lines in quote blocks are the words on the screen. Fault wording is copied from the
program catalog with example values. Mock times: NAS 21:45, cloud 21:46. Layout rules: `STATUS_AND_PLAN.md`.
These words are proposals until the owner approves each screen.

## D1 All good

Example date: Sat 5 Dec 2026. Base layout for every dashboard state.

> Dashboard · Backup history · Problems · Restore · Reports · Settings · Log out
>
> Your files are safe in 2 places
>
> You do not need to do anything.
>
> The main server · D:\ · FY26-27 · 14,820 files in the last backup
>
> AAM Backup copies only FY folders.
>
> The NAS: Safe. Last good backup: Last night, 21:52. Next backup: 5 Dec, 21:45.
>
> The cloud: Safe. Last good backup: Last night, 22:04. Next backup: 5 Dec, 21:46.
>
> Last weekly check: 28 Nov. All files are the same.
>
> Next weekly check: 5 Dec.
>
> NAS space: 1,200 GB free of 4,000 GB. Old versions use 300 GB.
>
> This week
>
> Recent backups · See all backups
>
> Reports · Download weekly report · Download monthly report · Send report now
>
Buttons on each destination card: Run backup now. In More details: Verify now.
>
> Variant, the NAS stays on:
>
> Card title: The NAS did not confirm that it turned off
>
> What happened: The backups finished, but the NAS (192.168.1.20) did not confirm that it turned off. This happened on 12 nights in a row.
>
> Is data at risk? No. Your backup is safe. The NAS uses power only while it is on.
>
> Step 1: Look at the NAS. If it is on, turn it off by hand.
>
> Step 2: If this happens again, tell support.
>
> Fault code AAM-NAS-06
>
> Banner, only when the supplied certificate cannot be used: AAM Backup uses the built-in certificate instead.

## D2 Two FY folders

Example date: Thu 14 Jan 2027. Joined wires.

> Your files are safe in 2 places
>
> FY26-27 · 14,820 files in the last backup
>
> FY27-28 · 120 files in the last backup

## D3 NAS did not start, 4 nights

Example date: Sat 5 Dec 2026. NAS branch red with the word Failed. Same layout for AAM-NAS-01, 03, 04, 07 and AAM-DST-12, 13.

> Your files are safe, but something needs your attention
>
> The NAS backup failed for 4 nights. The cloud backup is good.
>
> Needs your action
>
> Card title: The NAS did not start
>
> What happened: AAM Backup sent the wake-up signal (Wake-on-LAN) to the NAS (192.168.1.20). The NAS did not start in 15 minutes.
>
> Is data at risk? Your backup on the NAS is safe. The NAS does not yet have the changes that you made after 30 Nov, 21:52.
>
> Step 1: Turn on the NAS by hand. Then press Run backup now on the dashboard.
>
> Step 2: Tell support that the automatic wake-up must be checked.
>
> Fault code AAM-NAS-02
>
> Run backup now
>
> The NAS: Failed. Last good backup: 30 Nov, 21:52.
>
> The cloud: Safe. Last good backup: Last night, 22:04. Next backup: 5 Dec, 21:46.
>
> Other NAS cards:
>
> Card title: NAS not reachable
>
> What happened: The NAS (192.168.1.20) did not answer on the network. The NAS backup of FY26-27 did not run.
>
> Is data at risk? Your backup on the NAS is safe. The NAS does not yet have the changes that you made after 30 Nov, 21:52. The cloud backup is not affected.
>
> Step 1: Make sure that the NAS is turned on and that its network cable is connected.
>
> Step 2: Then press Run backup now on the dashboard. If it fails again, send this email to support.
>
> Fault code AAM-NAS-01
>
> Card title: The NAS did not accept the login
>
> What happened: The NAS did not accept the user name or password of AAM Backup, or this user cannot write to \\nas\backups now. This usually happens after someone changes the NAS password.
>
> Is data at risk? Your backup on the NAS is safe. AAM Backup cannot copy new files to the NAS until the login works.
>
> Step 1: If someone changed the NAS password, open Settings on the dashboard. Type the new password in the section "NAS password". Then press "Save NAS password".
>
> Step 2: If not, send this email to support.
>
> Fault code AAM-NAS-03
>
> Card title: NAS connection conflict (error 1219)
>
> What happened: Windows already has a connection to the NAS with a different user name. Windows does not allow a second connection for the backup.
>
> Is data at risk? Your backup on the NAS is safe. AAM Backup cannot copy new files to the NAS until you fix this.
>
> Step 1: If you can, restart the main server. This removes the old connections.
>
> Step 2: If it happens again, send this email to support.
>
> Fault code AAM-NAS-04
>
> Card title: Network error on the NAS
>
> What happened: The connection to the NAS stopped during the NAS backup of FY26-27.
>
> Is data at risk? Your backup on the NAS is safe. AAM Backup does not delete anything after an error. The NAS can miss the changes that you made after 30 Nov, 21:52.
>
> Step 1: Look at the NAS and its network cable.
>
> Step 2: If the next backup works, do nothing. You get an email only if it fails again. If it fails again, send this email to support.
>
> Fault code AAM-NAS-07
>
> Card title: The destination cannot be checked
>
> What happened: Before AAM Backup copies files, it checks that \\nas\backups is the correct place. It also counts the files that are there. That check failed. AAM Backup did not copy anything.
>
> Is data at risk? AAM Backup did not copy or delete anything. The NAS backup does not yet have the changes that you made after 30 Nov, 21:52.
>
> Step 1: If the next backup works, do nothing. You get an email only if it fails again.
>
> Step 2: If you get this email again, send it to support.
>
> Fault code AAM-DST-12
>
> Card title: AAM Backup cannot read the backup marker file
>
> What happened: The backup marker file (.AAM_TARGET_MOUNTED) at \\nas\backups is damaged. AAM Backup cannot prove that this is the correct destination.
>
> Is data at risk? AAM Backup did not copy or delete anything. The NAS backup does not yet have the changes that you made after 30 Nov, 21:52.
>
> Step 1: Do not delete or change the marker file.
>
> Step 2: Send this email to support.
>
> Fault code AAM-DST-13

## D4 Cloud failed, then solved

Example date: Thu 3 Dec 2026. Two views. Same layout for AAM-CLD-02 to 07.

> Your files are safe, but something needs your attention
>
> Card title: Cannot reach Google Cloud
>
> What happened: AAM Backup cannot connect to Google Cloud. The reason can be no internet, a DNS problem (a name lookup problem) or a firewall. The cloud backup of FY26-27 did not run.
>
> Is data at risk? Your backup in the cloud is safe. The cloud does not yet have the changes that you made after 1 Dec, 22:04. The NAS backup is not affected.
>
> Step 1: Make sure that the main server has internet. Open a web page on the main server to test it.
>
> Step 2: Then press Run backup now on the dashboard. If it fails again, send this email to support.
>
> Fault code AAM-CLD-01
>
> Run backup now
>
> After the next good backup:
>
> Your files are safe in 2 places
>
> Solved: The cloud backup works again since 3 Dec, 22:04.
>
> Other cloud cards:
>
> Card title: A firewall or antivirus blocks the secure connection to Google
>
> What happened: Your firewall or antivirus (for example HTTPS or web protection) examines the secure connection to Google. Google does not accept it.
>
> Is data at risk? Your backup in the cloud is safe. The cloud does not yet have the changes that you made after 30 Nov, 21:52.
>
> Step 1: Your IT person must exclude storage.googleapis.com and oauth2.googleapis.com from HTTPS inspection for the main server.
>
> Step 2: Then press Run backup now on the dashboard.
>
> Fault code AAM-CLD-02
>
> Card title: Google Cloud did not accept the login
>
> What happened: Google did not accept the cloud key of AAM Backup. The key can be expired, deleted, or without permissions.
>
> Is data at risk? Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until it has a valid key.
>
> Step 1: Send this email to support. Support must renew the cloud key.
>
> Step 2: Do not make or delete anything in the Google Cloud Console yourself.
>
> Fault code AAM-CLD-03
>
> Card title: Cloud key missing or invalid
>
> What happened: The cloud key on the main server is missing, or it is not a valid Google service-account key.
>
> Is data at risk? Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until it has a valid key.
>
> Step 1: Send this email to support. Support installs the key again. For this, support presses "Upload key" in Settings or uses aam set-secret gcs_key_json.
>
> Fault code AAM-CLD-04
>
> Card title: AAM Backup is not allowed to write in the cloud bucket
>
> What happened: Google accepted the login, but it does not allow AAM Backup to write files in the cloud bucket.
>
> Is data at risk? Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until the permission is correct.
>
> Step 1: Send this email to support. The key needs the Storage Object Admin role on this bucket.
>
> Fault code AAM-CLD-05
>
> Card title: Cloud bucket not found
>
> What happened: The cloud bucket in the cloud bucket does not exist, or the key cannot find it.
>
> Is data at risk? If someone deleted the bucket, the cloud backup can be lost. Your files on the main server and on the NAS are safe. No new files go to the cloud.
>
> Step 1: Send this email to support. Do not make a new bucket yourself.
>
> Fault code AAM-CLD-06
>
> Card title: Google Cloud account or quota problem
>
> What happened: Google stopped the upload because of a problem with the cloud account. For example: billing, a quota or a storage limit.
>
> Is data at risk? Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until someone fixes the account problem.
>
> Step 1: Send this email to support. Support checks the Google Cloud billing and quota pages.
>
> Fault code AAM-CLD-07

## D5 Main server was off

Example date: Fri 4 Dec 2026.

> Your files are safe, but something needs your attention
>
> The main server was off. AAM Backup missed 1 backup.
>
> Card title: Scheduled backup did not run
>
> What happened: The NAS backup did not run at 1 scheduled times. The main server was off, or the earlier backup did not finish.
>
> Is data at risk? AAM Backup did not change anything. The next backup copies the changes that you made after 30 Nov, 21:52.
>
> Step 1: If the next backup works, do nothing.
>
> Step 2: If this happens again, tell support. The main server can be off at night.
>
> Fault code AAM-RUN-06
>
> Run backup now
>
> This week: Thu · Failed

## D6 Clock wrong

Example date: Sat 5 Dec 2026. Variant AAM-CLK-02 (cannot check the clock). Wires grey. Run backup now says the backup waits for the clock.

> Backups are paused
>
> The clock of the main server is wrong. Paused since 4 Dec, 18:10.
>
> Next clock check: 5 Dec, 10:15.
>
> 2 backups wait for the clock.
>
> When the clock is correct: Backups started again at 10:15.
>
> Card title: Backups are paused: the clock of the main server is wrong
>
> What happened: The date or time of the main server is 2 days ahead. A wrong date can put files in the wrong financial year. AAM Backup paused backups, checks and year changes until the clock is correct. The dashboard shows a clock warning.
>
> Is data at risk? Your existing backups are safe. Files that you save while backups are paused are not backed up yet.
>
> Step 1: Ask your IT person to fix the date and time of the main server. If the date is more than 15 hours wrong, set the date and time by hand. Windows does not fix such a large error by itself. Otherwise, in Windows Settings choose Time and language, then press Sync now. If that does not fix it, set the date and time by hand.
>
> Step 2: When the clock is correct, do nothing. Backups start again by themselves a few minutes later, and you get an email.
>
> Fault code AAM-CLK-03
>
> Variant, the clock cannot be checked:
>
> Card title: Backups are paused: AAM Backup cannot check the clock of the main server
>
> What happened: The main server cannot connect to the internet to check its clock. Backups and checks are paused. They start again by themselves when AAM Backup can check the clock.
>
> Is data at risk? Your existing backups are safe. Files that you save while backups are paused are not backed up yet.
>
> Step 1: Make sure that the main server has internet access.
>
> Step 2: If it has, ask your IT person to allow HTTPS (port 443) to storage.googleapis.com. You get an email when backups run again.
>
> Fault code AAM-CLK-02

## D7 1 April

Example date: Thu 1 Apr 2027. Closed folder grey, no wire.

> Your files are safe in 2 places
>
> FY26-27: The last backup runs in the next backup. AAM Backup then closes this folder and keeps it safe.
>
> FY27-28
>
> After it succeeds: FY26-27 · Closed, kept safe

## D8 Old year held

Example date: Mon 3 May 2027. Confirm step before each button.

> Your files are safe, but something needs your attention
>
> Needs your action
>
> Card title: The final backup of the previous financial year did not succeed
>
> What happened: The last NAS backup of FY26-27 did not succeed after 1 April. The deadline 30 April is past. AAM Backup stopped the backup of FY26-27 until you decide.
>
> Is data at risk? Changes that you made to FY26-27 files after 31 Mar, 21:52 are not in this backup. AAM Backup backs up everything else as usual.
>
> Step 1: Open the dashboard. Fix the problem that the dashboard shows. Then press "Try for 7 more days" to try again. Or press "Accept and stop backing up this folder" if the missing changes are not important.
>
> Step 2: If you are not sure, call support before you press a button.
>
> Fault code AAM-FY-01
>
> Try for 7 more days
>
> Accept and stop backing up this folder
>
> Variant when the folder is empty:
>
> Card title: The folder of the previous financial year is empty at its final backup
>
> What happened: The final NAS backup of FY26-27 found that the FY26-27 folder is empty in the source and in the backup. An empty old year is not usual, so AAM Backup does not close it by itself. AAM Backup stopped the backup of FY26-27 until you decide.
>
> Is data at risk? If someone moved or deleted FY26-27 files by mistake, the backup does not have them. AAM Backup backs up everything else as usual.
>
> Step 1: Find out if the FY26-27 folder must be empty. Open the dashboard. If the files must be there, move them back first. Then press "Try for 7 more days". If the year is empty on purpose, press "Accept and stop backing up this folder".
>
> Step 2: If you are not sure, call support before you press a button.
>
> Fault code AAM-FY-04

## D9 Backup runs now

Example date: Sat 5 Dec 2026. The page loads again every 30 seconds. Verify now variant: The weekly check runs now.

> Backup runs now
>
> The NAS · FY26-27 · Started 21:45 · Copies files
>
> The cloud · Waits. It starts after the NAS.
>
> Do not turn off the main server during the backup.

## D10 First copy

Example date: Sat 5 Dec 2026. Needs data the program may not have: bytes copied so far.

> The first backup runs now
>
> The first backup can take several nights. This is normal.
>
> The cloud · 64 GB of 182 GB copied
>
> Then:
>
> Card title: The first full backup is complete
>
> What happened: The first full cloud backup is complete (182 GB). From now, AAM Backup copies only the changes each night.
>
> Is data at risk? No. The cloud backup has all your files now.
>
> Step 1: Do nothing. If you do not get the weekly report on Monday, call us.
>
> Fault code AAM-RUN-07

## D11 NAS off, cloud manual only

Example date: Sat 5 Dec 2026. If neither destination has a recent backup, use the not safe headline.

> Your files are safe in 1 place
>
> The NAS: Off since 1 Dec.
>
> The cloud: Manual only. AAM Backup copies to the cloud only when you press Run backup now.
>
> Card title: The destination is turned off and has open problems
>
> What happened: Someone turned off the NAS backup on 1 Dec. These problems are still open: The NAS did not start. This is the last email about them while the NAS backup is off.
>
> Is data at risk? AAM Backup does not run the NAS backup while it is turned off. AAM Backup keeps the backup that is there.
>
> Step 1: If someone turned off the NAS backup on purpose, press "Close these problems" on the dashboard.
>
> Step 2: If not, turn on the schedule again in Settings. Or call support.
>
> Fault code AAM-DST-14
>
> Close these problems

## D12 Whole folder

Example date: Sat 5 Dec 2026. No FY rows, one wire start.

> Your files are safe in 2 places
>
> The main server · D:\Data · 14,820 files in the last backup
>
> AAM Backup copies the whole folder.

## D13 Files not backed up

Example date: Sat 5 Dec 2026. Show 10 paths, then: and 5 more.

> Your files are safe, but something needs your attention
>
> Card title: AAM Backup did not back up some files for 3 or more nights
>
> What happened: During the NAS backup of FY26-27, AAM Backup could not read 12 files or folders on 3 or more nights in a row (the longest: 4 nights). The backup does not have their latest versions: Tally\data\Company.900, Accounts\Book1.xlsx
>
> Is data at risk? The backup does not have the latest versions of these files. AAM Backup backs up all other files.
>
> Step 1: Close the programs that keep these files open (for example Tally or Excel) before the time of the backup. Or make sure that AAM Backup can read the files.
>
> Step 2: If the programs must stay open, tell support.
>
> Fault code AAM-LCK-01
>
> Card title: Some file or folder names cannot be backed up
>
> What happened: 2 files or folders in FY26-27 have a name that AAM Backup cannot copy. The name ends in a dot or a space, or it is a reserved Windows name such as NUL. AAM Backup did not back up these files on the NAS, in the cloud, or both: Scans\bill. , NUL
>
> Is data at risk? These files or folders are not in the backup on the NAS, in the cloud, or both. AAM Backup backs up all other files and removes old copies as usual.
>
> Step 1: Rename each file or folder. Remove the dot or space at the end of the name. Or give a reserved name, such as NUL, a different name.
>
> Step 2: The next backup copies them. You get one more email when no files are left.
>
> Fault code AAM-NAM-01
>
> Files skipped because they were open
>
> File · First night · Last night
>
> Card title: Backups run without a snapshot
>
> What happened: The NAS backup ran without a snapshot on 3 nights in a row. A snapshot is a frozen view of the source drive. Without it, AAM Backup read the files directly from the drive.
>
> Is data at risk? AAM Backup can skip files that are open at backup time. AAM Backup backs up all other files.
>
> Step 1: Send this email to support. Support must check the Windows snapshot service (Volume Shadow Copy) on the main server.
>
> Fault code AAM-SNP-01

## D14 Email does not work

Example date: Sat 5 Dec 2026. Second banner text: AAM Backup could not send email since 3 Dec. (AAM-MAIL-02)

> Email does not work. Gmail did not accept the app password.
>
> Backups continue. This dashboard shows every problem.
>
> Make a new app password. Open Settings.
>
> Open Settings
>
> 3 emails wait to be sent
>
> 4 Dec, 22:10 · [AAM Backup ACTION] The NAS did not start
>
> Outside watch: last signal 4 Dec, 22:05
>
> Card title: Gmail did not accept the app password
>
> What happened: Gmail did not accept the app password. AAM Backup cannot send emails.
>
> Is data at risk? Backups continue, but AAM Backup cannot tell you about problems by email.
>
> Step 1: Make a new app password in the Google account of the sender address. Open Settings on the dashboard. In the section "Gmail app password", paste it and press "Save app password".
>
> Fault code AAM-MAIL-01
>
> Second variant:
>
> Card title: AAM Backup could not send an email
>
> What happened: AAM Backup could not send an email. The main server has no connection to the email server (SMTP), or the email server did not accept the email.
>
> Is data at risk? Backups continue, but you can miss a warning email. The dashboard shows every problem.
>
> Step 1: Make sure that the main server has an internet connection.
>
> Step 2: If this banner stays, call support.
>
> Fault code AAM-MAIL-02

## D15 First run

Example date: Sat 5 Dec 2026. Empty This week and Recent backups.

> Nothing is backed up yet
>
> The first backup starts at 21:45. You can also press Run backup now.
>
> No backups yet.

## D16 Phone

Example date: Sat 5 Dec 2026. 390 wide, one column, wires hidden, compact menu.

> Same words as D3.

## D17 Source folder problem

Example date: Sat 5 Dec 2026. Both branches red.

> AAM Backup does not copy your new files. Do the steps below.
>
> The backup that you have stays safe.
>
> Card title: Source folder not found
>
> What happened: AAM Backup cannot find D:\ on the main server. The NAS backup of FY26-27 did not run.
>
> Is data at risk? Your backup is safe. AAM Backup did not copy or delete anything. Files that you save after 30 Nov, 21:52 are not backed up until you fix this.
>
> Step 1: Make sure that D:\ opens in File Explorer on the main server. If a drive is not connected, connect it. If someone renamed or moved the folder, give it its first name and move it to its first place.
>
> Step 2: Then press Run backup now on the dashboard. Or wait for the next backup. If you cannot find the folder, send this email to support.
>
> Fault code AAM-SRC-01
>
> Run backup now
>
> Variants:
>
> Card title: Source folder cannot be read
>
> What happened: AAM Backup cannot open D:\. Someone can have changed the permissions of the folder.
>
> Is data at risk? Your backup is safe. AAM Backup did not copy or delete anything. Files that you save after 30 Nov, 21:52 are not backed up until you fix this.
>
> Step 1: Send this email to support. Support makes sure that the backup account can read the folder.
>
> Step 2: Do not change the permissions of the folder.
>
> Fault code AAM-SRC-02
>
> Card title: The source folder is empty but the backup has files
>
> What happened: D:\ has no files, but the NAS backup has 12 files of FY26-27. AAM Backup stopped the backup. This prevents an empty or disconnected folder from removing your backup.
>
> Is data at risk? No. AAM Backup did not delete anything from the backup. Your files of FY26-27 are still in the NAS backup.
>
> Step 1: Look in D:\ on the main server for your files. If a drive is not connected, connect it. If someone moved the files by mistake, move them back. The next backup then continues by itself.
>
> Step 2: Press "Stop backing up this folder (keep the backup)" on the dashboard only if someone emptied or moved this folder on purpose. If you are not sure, call support.
>
> Fault code AAM-SRC-03
>
> Stop backing up this folder (keep the backup)

## D18 Changed drive or destination

Example date: Sat 5 Dec 2026. No button on DST-07 and DST-10. Confirm step before each button.

> Your files are safe, but something needs your attention
>
> Card title: The source drive is different
>
> What happened: The disk that holds D:\ is not the disk that AAM Backup saved at setup. Its volume serial number is different. This is normal after someone replaces the disk or restores it from a backup. The backup continued as usual.
>
> Is data at risk? No, if someone changed the disk on purpose. If nobody changed it, AAM Backup can read a different disk than before.
>
> Step 1: If someone replaced or restored the disk on purpose, confirm the notice on the dashboard.
>
> Step 2: If nobody changed the disk, call support before the next backup.
>
> Fault code AAM-SRC-05
>
> I changed the drive
>
> Card title: New empty destination
>
> What happened: \\nas\backups is empty, but the main server saved to a different destination before. This is normal after someone sets up a new NAS, disk or bucket. It is a problem if someone changed the destination by mistake.
>
> Is data at risk? AAM Backup did not copy or delete anything. Your older backup is still in the first destination.
>
> Step 1: If you expect this new destination, press "Use this destination" on the dashboard. AAM Backup then starts the first full backup by itself. It can take several nights.
>
> Step 2: If you do not expect a new destination, do not press it. Call support.
>
> Fault code AAM-DST-09
>
> Use this destination
>
> Card title: The destination is a different disk or cloud bucket
>
> What happened: \\nas\backups has a different backup marker (a small file that shows which backup belongs here). It can be a different NAS, disk or cloud bucket. AAM Backup stopped. This prevents AAM Backup from writing your files to the wrong place.
>
> Is data at risk? AAM Backup did not copy or delete anything. Your last good backup (30 Nov, 21:52) is in the first destination.
>
> Step 1: If you or support replaced the NAS, disk or bucket on purpose, press "Use this destination" on the dashboard.
>
> Step 2: If you did not, or you are not sure, do not press it. Call support.
>
> Fault code AAM-DST-08
>
> Use this destination
>
> Card title: The destination is the main server
>
> What happened: The destination \\nas\backups is the main server. It is not a separate NAS or the cloud. A copy on the main server does not protect you. AAM Backup stopped.
>
> Is data at risk? AAM Backup did not copy or delete anything. Until you fix this, you have no separate backup.
>
> Step 1: Do not press any button on the dashboard for this email.
>
> Step 2: Send this email to support. The destination setting is wrong. Support must fix it.
>
> Fault code AAM-DST-07
>
> Card title: The destination has files but no backup marker
>
> What happened: \\nas\backups has files, but it does not have the backup marker file. It can be a different disk or folder. AAM Backup stopped. This prevents AAM Backup from overwriting or deleting the files.
>
> Is data at risk? AAM Backup did not copy or delete anything, there or in any other place.
>
> Step 1: Do not press "Use this destination" unless support tells you to.
>
> Step 2: Send this email to support.
>
> Fault code AAM-DST-10
>
> Card title: The source layout is different
>
> What happened: Someone changed the source layout from year folders to the whole folder (or the reverse). \\nas\backups has the other layout. AAM Backup did not change anything.
>
> Is data at risk? AAM Backup did not copy or delete anything. AAM Backup keeps the backup that is at \\nas\backups.
>
> Step 1: If the change is a mistake, change the layout back to the first layout. The next backup then runs as before.
>
> Step 2: If you want the change, set this destination to a new, empty folder or prefix (the folder name in a cloud bucket). Then approve it on the dashboard. If you are not sure, call support.
>
> Fault code AAM-DST-15

## D19 NAS full

Example date: Sat 5 Dec 2026. 80% warning shows on the NAS card.

> Your files are safe, but something needs your attention
>
> Card title: NAS is full
>
> What happened: The NAS has 40 GB of free space, but the next backup of FY26-27 needs about 65 GB. AAM Backup did not start. This prevents the NAS from becoming full.
>
> Is data at risk? Your backup on the NAS is safe. The NAS does not yet have the changes that you made after 30 Nov, 21:52.
>
> Step 1: Make more free space on the NAS, or add a disk. Do not delete the backup folders (the FY folders and _versions). AAM Backup removes old versions in _versions by itself when they are old enough.
>
> Step 2: Then press Run backup now on the dashboard. If you are not sure what to delete, call support.
>
> Fault code AAM-DST-11
>
> Run backup now
>
> NAS space: 40 GB free of 4,000 GB. The NAS is 99% full.
>
> At 80%: The NAS is 80% full. Make more free space.
>
> Variant:
>
> Card title: AAM Backup cannot measure the free space on the NAS
>
> What happened: AAM Backup cannot measure the free space on the NAS. AAM Backup did not start, because a full NAS can stop the backup before the end.
>
> Is data at risk? Your backup on the NAS is safe. The NAS does not yet have the changes that you made after 30 Nov, 21:52.
>
> Step 1: If the next backup works, do nothing. You get an email only if it fails again.
>
> Step 2: If you get this email again, send it to support.
>
> Fault code AAM-NAS-05

## D20 Check problem

Example date: Sat 5 Dec 2026. Link to the file list in Backup history.

> Your files are safe, but something needs your attention
>
> Card title: Daily check found differences after the copy
>
> What happened: The check after the NAS backup of FY26-27 found 12 files that are different in D:\ and in the backup.
>
> Is data at risk? These files can be wrong in the backup. AAM Backup checked all other files and they are correct.
>
> Step 1: If the next backup works, do nothing. You get an email only if it fails again. The next backup copies and checks the files again.
>
> Step 2: If you get this email again, send it to support. The list of files is on the dashboard.
>
> Fault code AAM-CHK-01
>
> Run backup now
>
> Card title: The weekly check found differences
>
> What happened: The weekly check compared every file of FY26-27. It found 12 files that are different in D:\ and in the NAS backup.
>
> Is data at risk? These files can be wrong in the backup. Do not delete anything.
>
> Step 1: Send this email to support. The list of files is on the dashboard (run details).
>
> Fault code AAM-AUD-01
>
> Verify now
>
> Variants:
>
> Card title: The daily check did not run
>
> What happened: The NAS backup of FY26-27 copied the files, but the check after the copy did not run. AAM Backup cannot prove that the copy is complete.
>
> Is data at risk? Probably not, but AAM Backup did not prove it for the latest changes.
>
> Step 1: If the next backup works, do nothing. You get an email only if it fails again.
>
> Step 2: If you get this email again, send it to support.
>
> Fault code AAM-CHK-02
>
> Card title: The weekly check did not finish
>
> What happened: The weekly check of the NAS did not finish. This does not mean that your files are different.
>
> Is data at risk? No. The nightly backups and daily checks continue.
>
> Step 1: If it works next week, do nothing.
>
> Step 2: If it happens again, tell support.
>
> Fault code AAM-AUD-02

## D21 FY folder missing or doubled

Example date: Sat 5 Dec 2026. Not safe only when no other FY folder is backed up.

> AAM Backup does not copy your new files. Do the steps below.
>
> Card title: Financial-year folder missing or renamed
>
> What happened: The folder of FY26-27, with the name FY26-27, is not in D:\ now. AAM Backup backed it up before. Someone can have renamed, moved or deleted it. AAM Backup stopped the backup of FY26-27. AAM Backup backs up the other years as usual.
>
> Is data at risk? Your backup of FY26-27 is safe. AAM Backup did not copy or delete anything. Files that you save in FY26-27 are not backed up until the folder is back.
>
> Step 1: Find out what happened to FY26-27 on the main server. If someone renamed it, give it its first name. A small change in capital letters or spaces is not a problem. If someone moved or deleted it, get it back.
>
> Step 2: The next backup continues by itself, and you get one more email. AAM Backup never makes this folder again by itself. If you are not sure, call support.
>
> Fault code AAM-FY-05
>
> Card title: Two folders for one financial year
>
> What happened: D:\ has more than one folder for FY26-27: FY26-27, FY 2026-27. AAM Backup cannot know which folder is correct. AAM Backup stopped the backup of FY26-27. AAM Backup backs up the other years as usual.
>
> Is data at risk? Your backup of FY26-27 is safe. AAM Backup did not copy or delete anything. Files that you save in FY26-27 are not backed up until only one folder is left.
>
> Step 1: Keep one folder for FY26-27. Move the files from the other folders into it. Then delete the empty folders.
>
> Step 2: The next backup continues by itself, and you get one more email. If you are not sure, call support.
>
> Fault code AAM-FY-06
>
> Stop backing up this folder (keep the backup)
>
> Variants (next folder cannot be made):
>
> Card title: AAM Backup could not make the next financial-year folder
>
> What happened: AAM Backup tried to make the folder FY27-28 in D:\ for the next financial year. Windows did not allow it.
>
> Is data at risk? No, not yet. AAM Backup backs up the files that you save in FY27-28 when the folder exists.
>
> Step 1: Make the folder FY27-28 in D:\.
>
> Step 2: If that fails too, send this email to support.
>
> Fault code AAM-FY-03
>
> Card title: Financial-year folder could not be created
>
> What happened: AAM Backup tried to make the folder FY27-28 in D:\ for the new financial year. Windows did not allow it.
>
> Is data at risk? Your backups are safe. AAM Backup cannot save files for FY27-28 in the expected folder. AAM Backup does not back up these files until the folder exists.
>
> Step 1: Make the folder FY27-28 in D:\. Right-click, choose New, then choose Folder.
>
> Step 2: If this also fails, send this email to support.
>
> Fault code AAM-SRC-04

## D22 Backup not complete

Example date: Sat 5 Dec 2026.

> Your files are safe, but something needs your attention
>
> Card title: Some files could not be copied
>
> What happened: During the NAS backup of FY26-27, AAM Backup could not copy 12 files. AAM Backup copied all other files. AAM Backup deleted no files from the backup.
>
> Is data at risk? The backup does not have the latest versions of those files yet.
>
> Step 1: If the next backup works, do nothing. You get an email only if it fails again. The next backup tries to copy them again.
>
> Step 2: If you get this email again, send it to support. The list is on the dashboard.
>
> Fault code AAM-RUN-02
>
> Run backup now
>
> Variants:
>
> Card title: Backup reached its time limit
>
> What happened: The NAS backup of FY26-27 reached its time limit and stopped. The next backup does the rest. You get this email when this happens on the number of nights in a row that you set in Settings, Email, "Nights at the time limit before an email" (3 if you did not change it). For fewer nights, the dashboard shows the problem, but you get no email.
>
> Is data at risk? AAM Backup did not copy some files yet. Only the older backup has them.
>
> Step 1: Tell support. The time limit can be too short, or the changes are too big for one night.
>
> Step 2: You get one more email when a backup finishes in time.
>
> Fault code AAM-RUN-01
>
> Card title: AAM Backup skipped a financial year because of the time limit
>
> What happened: The NAS backup used all of its time for the night before it reached FY26-27. AAM Backup skipped FY26-27 in this backup.
>
> Is data at risk? The next backup copies the changes to FY26-27 that you made after 30 Nov, 21:52.
>
> Step 1: If this happens one time, do nothing.
>
> Step 2: If it happens again, tell support. The time limit can be too short.
>
> Fault code AAM-RUN-03
>
> Card title: The backup stopped before the end
>
> What happened: The NAS backup of FY26-27 stopped before the end. The main server restarted, or AAM Backup stopped. The automatic second try did not succeed.
>
> Is data at risk? Your backup is safe. The backup can miss the changes that you made after 30 Nov, 21:52.
>
> Step 1: If the main server restarted for a Windows update, do nothing. The next backup runs again.
>
> Step 2: If this happens again, tell support.
>
> Fault code AAM-RUN-04
>
> Card title: The backup stopped before the end two times. AAM Backup did not start it again
>
> What happened: The NAS backup of FY26-27 stopped before the end two times in a row. AAM Backup did not start it a third time.
>
> Is data at risk? AAM Backup does not back up the changes that you made after 30 Nov, 21:52 until support fixes the problem.
>
> Step 1: Send this email to support immediately.
>
> Step 2: When support has fixed the cause, support can start the backup again with Run backup now.
>
> Fault code AAM-RUN-05

## D23 Backup overdue

Example date: Sat 5 Dec 2026.

> AAM Backup does not copy your new files. Do the steps below.
>
> Last good backup: 6 days ago.
>
> Card title: Backup overdue
>
> What happened: AAM Backup has not made a good NAS backup since 29 Nov, 21:52. This is longer than the schedule allows.
>
> Is data at risk? The backup can miss the changes that you made after 29 Nov, 21:52.
>
> Step 1: Open the dashboard. Look at the latest runs of the NAS backup.
>
> Step 2: Send this email to support.
>
> Fault code AAM-SYS-03
>
> Run backup now

## D24 Program or main server problem

Example date: Sat 5 Dec 2026. One card at a time. Headline not safe if no destination has a good recent backup.

> Your files are safe, but something needs your attention
>
> Card title: The disk of the main server is almost full
>
> What happened: The disk of the main server that holds the AAM Backup records has only 40 GB of free space. The backup did not start.
>
> Is data at risk? Your existing backups are safe. AAM Backup does not back up new files until there is more free space.
>
> Step 1: Make more free space on the system disk (C:) of the main server.
>
> Step 2: If you are not sure what to delete, call support.
>
> Fault code AAM-SYS-05
>
> Card title: AAM Backup had an unexpected error
>
> What happened: AAM Backup had an unexpected error during the NAS backup.
>
> Is data at risk? Your backup is safe. The backup can miss the changes that you made after 30 Nov, 21:52.
>
> Step 1: Send this email to support.
>
> Fault code AAM-SYS-13
>
> Card title: AAM Backup cannot read the stored passwords
>
> What happened: AAM Backup could not read its stored passwords and keys on the main server.
>
> Is data at risk? Your existing backups are safe, but AAM Backup makes no new backups until you fix this.
>
> Step 1: Send this email to support. This is urgent.
>
> Fault code AAM-SYS-14
>
> Card title: The copy tool has a wrong version
>
> What happened: The copy tool (rclone) on the main server is v1.70.0. This is not the version that we tested with AAM Backup.
>
> Is data at risk? Your existing backups are safe. AAM Backup makes no new backups until someone installs the correct version.
>
> Step 1: Send this email to support. Support installs AAM Backup again.
>
> Fault code AAM-TOOL-01
>
> Card title: The copy tool made no progress and AAM Backup stopped it
>
> What happened: The NAS backup of FY26-27 made no progress for 30 minutes (or used more than its time) and AAM Backup stopped it.
>
> Is data at risk? Your backup is safe. AAM Backup does not delete anything after a stop. The backup can miss the changes that you made after 30 Nov, 21:52.
>
> Step 1: If the next backup works, do nothing. You get an email only if it fails again.
>
> Step 2: If you get this email again, send it to support.
>
> Fault code AAM-TOOL-02
>
> Card title: The copy tool is missing or cannot start
>
> What happened: The copy tool that AAM Backup needs is missing on the main server, or it cannot start. An antivirus can block it.
>
> Is data at risk? Your existing backups are safe. AAM Backup makes no new backups until you fix this.
>
> Step 1: Send this email to support.
>
> Fault code AAM-TOOL-03
>
> Card title: AAM Backup cannot trust the result of the copy tool
>
> What happened: The NAS backup of FY26-27 ended in an unexpected way. AAM Backup cannot prove that it copied every file.
>
> Is data at risk? Your backup is safe. AAM Backup does not delete anything in this case. The backup can miss the changes that you made after 30 Nov, 21:52.
>
> Step 1: If the next backup works, do nothing. You get an email only if it fails again. The next backup checks every file again.
>
> Step 2: If you get this email again, send it to support.
>
> Fault code AAM-TOOL-04
>
> Card title: Watchdog cannot save its notes: no automatic restarts
>
> What happened: The watchdog restarts AAM Backup if it stops or does not respond. The watchdog cannot save its notes file on the main server.
>
> Is data at risk? Your existing backups are safe. Until support fixes this, the watchdog does not restart or stop AAM Backup. If AAM Backup stops, it stays stopped.
>
> Step 1: Send this email to support.
>
> Fault code AAM-SYS-15
>
> Card title: Automatic restart paused (AAM Backup already restarted in the last 24 hours)
>
> What happened: AAM Backup already restarted automatically in the last 24 hours. The watchdog does not restart it again. This prevents endless restarts.
>
> Is data at risk? Your existing backups are safe, but AAM Backup makes no new backups until you fix this.
>
> Step 1: Send this email to support. This is urgent.
>
> Fault code AAM-SVC-03
>
> Banner:
>
> Card title: AAM Backup restored its records from an earlier copy
>
> What happened: AAM Backup found that its records are damaged. AAM Backup restored them from the copy of 3 Dec. The records of backups after that time are missing.
>
> Is data at risk? No. Your backups are safe. Only the history on the dashboard is shorter.
>
> Step 1: Do nothing. If this happens again, tell support.
>
> Fault code AAM-SYS-10
>
> Service cards:
>
> Card title: AAM Backup did not stop correctly and the watchdog ended it by force
>
> What happened: AAM Backup did not stop correctly. The watchdog ended it by force.
>
> Is data at risk? No. AAM Backup starts an interrupted backup again by itself.
>
> Step 1: Do nothing. If this happens again, tell support.
>
> Fault code AAM-SVC-02
>
> Card title: AAM Backup stopped responding and the watchdog restarted it
>
> What happened: AAM Backup stopped responding. The watchdog restarted it.
>
> Is data at risk? No. AAM Backup starts an interrupted backup again by itself.
>
> Step 1: Do nothing. If this happens again, tell support.
>
> Fault code AAM-SVC-04

## D25 Backups stopped

Example date: Sat 5 Dec 2026. Mostly email only: the dashboard may not start. Confirm with the build.

> Backups are stopped
>
> AAM Backup makes no new backups. Call support.
>
> Card title: The AAM Backup records are damaged and AAM Backup could not restore them
>
> What happened: The records of AAM Backup are damaged. AAM Backup cannot open a good copy. AAM Backup does not start.
>
> Is data at risk? Your existing backups are safe, but AAM Backup makes no new backups until you fix this.
>
> Step 1: Send this email to support. This is urgent.
>
> Fault code AAM-SYS-11
>
> Card title: The settings file is not valid: backups stopped
>
> What happened: The settings file of AAM Backup has an error. AAM Backup does not start.
>
> Is data at risk? Your existing backups are safe, but AAM Backup makes no new backups until you fix this.
>
> Step 1: Send this email to support. Do not change the settings file by hand.
>
> Fault code AAM-SYS-12
>
> Card title: AAM Backup stopped and could not be started again
>
> What happened: AAM Backup on the main server is stopped. AAM Backup could not start it again by itself.
>
> Is data at risk? Your existing backups are safe, but AAM Backup makes no new backups until you fix this.
>
> Step 1: Send this email to support. This is urgent.
>
> Fault code AAM-SVC-01
>
> Email only, the dashboard cannot start:
>
> Card title: The dashboard cannot start: its port is in use
>
> What happened: The dashboard cannot start. Another program uses port 8443.
>
> Is data at risk? Your backups are safe and continue as usual. Only the dashboard is not available.
>
> Step 1: Stop the other program, or change the dashboard port with an answers file. Then restart the Windows service of AAM Backup.
>
> Fault code AAM-WEB-01

## D26 Many files deleted

Example date: Sat 5 Dec 2026. A notice, no approval button.

> Your files are safe, but something needs your attention
>
> Card title: Many files were deleted from the backup
>
> What happened: The NAS backup of FY26-27 removed 12 files from the backup. This is more than the limit of 500. Someone deleted, moved or renamed the files on the main server. Folders with the most deletions: Clients\2026, Scans
>
> Is data at risk? No, not yet. AAM Backup keeps the removed files for 90 days in the old versions of the backup. You can restore them.
>
> Step 1: Ask your staff if they deleted or moved these files on purpose. If they did, do nothing.
>
> Step 2: If they did not, call support immediately. Support can restore the files in the next 90 days.
>
> Fault code AAM-DEL-01

## P1 Problems

Example date: Sat 5 Dec 2026. One card per open problem, worst first. Buttons as on D8, D11, D17, D18.

> Problems
>
> Needs your action
>
> The NAS · FY26-27 · Since 1 Dec
>
> What happened · What AAM Backup did · What you must do
>
> Press this button?
>
> Yes, do this · No, go back
>
> Log in as an admin to press this button.
>
> Closed in the last 30 days

## P2 No problems

Example date: Sat 5 Dec 2026.

> Problems
>
> No problem is open.
>
> Closed in the last 30 days
>
> The NAS did not start · 1 Dec to 3 Dec · Solved

## H1 Backup history

Example date: Sat 5 Dec 2026. Kinds: Backup, Weekly check. Result words as in SCENARIOS section 2.

> Backup history
>
> All · The NAS · The cloud
>
> Date and time · Destination · FY folder · Kind · Result · Problem
>
> 4 Dec, 21:45 · The NAS · FY26-27 · Backup · Safe
>
> No backups yet.

## H2 Backup detail

Example date: Sat 5 Dec 2026. No Cleanup or Plan for deleted files sections (old data).

> Backup 214
>
> Safe
>
> The NAS · FY26-27
>
> Started 4 Dec, 21:45 · Ended 21:52
>
> 42 files copied · 1.3 GB
>
> Daily check: All files are the same.
>
> Files skipped because they were open
>
> Files that are different
>
> This backup started late.
>
> Backed up without a snapshot
>
> What happened · Is data at risk? · What to do
>
> AAM Backup could not read the details of this backup.

## S1 Settings

Example date: Sat 5 Dec 2026. Advanced fields closed inside fold-outs. Each field keeps today's hint. Weekly check rule: if its night is not ticked, it runs with the next ticked day.

> Settings
>
> AAM Backup saves nothing unless every field is correct.
>
> Firm: Firm name
>
> Files to back up: Source folder · Browse for a folder · Source mode (read only)
>
> Financial year: Back up the next FY folder from · Turn off the early next FY folder · Last day for the old FY folder
>
> Backup to the cloud: On · Manual only · Off · Cloud bucket name · Folder in the bucket (prefix) · Backup days (Mon Tue Wed Thu Fri Sat Sun) · Backup time · Time limit (hours) · Bandwidth limit · I turned on bucket versioning
>
> Backup to the NAS: On · Manual only · Off · NAS folder path · NAS user name · Backup days · Backup time · Time limit (hours) · Bandwidth limit · Keep old versions (days) · Turn on the NAS before the backup (Wake-on-LAN) · Wake-on-LAN MAC address · Wake-on-LAN broadcast address · Turn off the NAS after the backup
>
> Night window: Night window starts · Night window ends
>
> Weekly check and reports: Weekly check nights (read only) · Weekly check: time limit (hours) · Send the weekly report · Send the monthly report
>
> Email: Email server (SMTP host) · Email server port (SMTP port) · Email server user name · Sender address · Alert recipients · Report recipients · Support email addresses · Nights at the time limit before an email · Large deletions: send an email at · Outside watch address (for the IT person)
>
> Network: Proxy
>
> Dashboard: Dashboard address (host:port) · Public address
>
> Save settings
>
> Gmail app password: set / not set · New app password · Save app password
>
> NAS password: New NAS password · Save NAS password
>
> Google Cloud key: Key file (.json) · Upload key
>
> My password: New password · Repeat the new password · Change password
>
> Users · Who did what
>
> Check now · Send test email · Restart AAM Backup
>
> Type a time from 18:00 to 23:30.
>
> This change is not in use yet. Restart AAM Backup.
>
> Restart AAM Backup now

## S2 Settings helpers

Example date: Sat 5 Dec 2026. Viewer cannot open.

> Choose a folder
>
> Use this folder · Up one level · All drives · Back to the settings
>
> No folders inside this one.
>
> Result of the check
>
> Check · Result · What was found · What to do
>
> Test email sent.
>
> AAM Backup does not restart while a backup runs.

## R1 Restore

Example date: Sat 5 Dec 2026. Keep today's old-version folder explanation. Hide a section for a destination that is off and has no backup.

> Restore
>
> These are instructions. This page does not change any file.
>
> Restore from the NAS
>
> The backup of FY26-27 is in this folder: \\nas\backups\FY26-27
>
> Open File Explorer on an office computer. Paste the path in the address bar.
>
> Copy the files that you need into a new folder.
>
> Do not copy over your files before you check them.
>
> Restore from the cloud
>
> On the main server, open Start > AAM Backup > Restore from cloud.
>
> To restore one file or an older version, call support.

## RP1 Reports

Example date: Sat 5 Dec 2026.

> Reports
>
> Send report now
>
> Weekly · 23 Nov to 29 Nov · Open · PDF · CSV
>
> Monthly · November 2026 · Open · PDF · CSV
>
> No weekly period has ended yet.
>
> AAM Backup sent the report.
>
> AAM Backup could not send the report.

## RP2 Weekly report

Example date: week 23 to 29 Nov 2026. Monthly uses the same layout.

> Weekly report, 23 Nov to 29 Nov
>
> All backups were good.
>
> or: 2 problems need your attention.
>
> The NAS · FY26-27: Last good backup · Good nights 7 · Failed nights 0 · Last check: All files are the same.
>
> Files that AAM Backup copied or fixed: 3
>
> NAS space: 1,200 GB free of 4,000 GB. Old versions use 300 GB.
>
> The NAS is 80% full. Make more free space.
>
> Open problems · Solved problems
>
> Who did what
>
> AAM Backup did not record a NAS backup in this period. Call support now.
>
> Line for a period with no backup:
>
> Card title: No backups recorded in this period
>
> What happened: AAM Backup did not record a NAS backup in the week of 23 Nov.
>
> Is data at risk? The backup can miss the changes that you made after 30 Nov, 21:52.
>
> Step 1: Call support now.
>
> Fault code AAM-RPT-01

## RP3 Report PDF

Example date: same. A4, readable in black and white.

> Same words as RP2.

## E1 Problem email

Example date: Sat 5 Dec 2026. One column, one button. One email per problem per destination, both FY folders listed.

> Subject: [AAM Backup ACTION] The NAS did not start
>
> Card title: The NAS did not start
>
> What happened: AAM Backup sent the wake-up signal (Wake-on-LAN) to the NAS (192.168.1.20). The NAS did not start in 15 minutes.
>
> Is data at risk? Your backup on the NAS is safe. The NAS does not yet have the changes that you made after 30 Nov, 21:52.
>
> Step 1: Turn on the NAS by hand. Then press Run backup now on the dashboard.
>
> Step 2: Tell support that the automatic wake-up must be checked.
>
> Fault code AAM-NAS-02
>
> Open the AAM Backup dashboard
>
> If you do not get the weekly report on Monday, call us.
>
> Other tags: [AAM Backup CRITICAL] · [AAM Backup WARNING]

## E2 Solved and information email

Example date: Sat 5 Dec 2026. One column, one button. One email per problem per destination, both FY folders listed.

> Subject: [AAM Backup RESOLVED] The NAS did not start
>
> The problem is solved.
>
> What was wrong · First reported · Fixed by
>
> Open the AAM Backup dashboard
>
> Information: [AAM Backup INFO] The first full backup is complete

## E3 Report email

Example date: Sat 5 Dec 2026. One column, one button. One email per problem per destination, both FY folders listed.

> Subject: [AAM Backup REPORT] Weekly report, 23 Nov to 29 Nov
>
> All backups were good.
>
> The report is attached.
>
> Open the AAM Backup dashboard

## L1 Log in

Example date: -. Name field is new (personal accounts).

> Log in
>
> Name
>
> Password
>
> The name or password is not correct.
>
> Too many tries. Wait, then try again.
>
> Log in again to confirm this change.

## L2 Restarting and messages

Example date: -.

> AAM Backup restarts now
>
> Wait 1 minute. Then open the dashboard.
>
> Open the AAM Backup dashboard
>
> This page does not exist.
>
> Only an admin can do this.

## L3 Not set up

Example date: -. The command changes if accounts replace the two passwords.

> AAM Backup has no admin password yet
>
> On the main server, type this command: aam set-password admin

## U1 Users

Example date: -. Admin only.

> Users
>
> Name · Role · Last login
>
> Admin · Viewer
>
> Add user
>
> Remove user
>
> Reset password
>
> You cannot remove the last admin.

## U2 Who did what

Example date: -. Admin only.

> Who did what
>
> Person · Date
>
> 5 Dec, 10:12 · Anu · Pressed Run backup now (the NAS)
>
> No actions on these dates.

## Wording to settle

- AAM-AUD-01 says "run details" and AAM-SYS-03 says "latest runs". The pages are now named Backup history, so the build must change both texts.
- "did not run" (a backup) is kept: it is plain English. "Sync now" is the name of a Windows button. "aam set-password" is a command.

