# Follow-up survey for the server's IT contact (before AAM Backup v1 install)

Decision basis: P172 (survey goes to the client before install), P168 (the server is a production domain controller), P188 (one read-only clock rule on every server).

## Purpose

We will install AAM Backup version 1 on the server. Before we do, we need to know a few things about the server, its clock, its shadow copies and its disks. Every command below is **read-only**. Please run them in an **elevated PowerShell** (right-click PowerShell and choose "Run as administrator"). Please copy the output and send it back, or send a screenshot if the output is long.

Nothing in these commands changes the server. They only read settings and lists.

## Items

Replace `<DATA_ROOT>` with the drive or folder where the business data is kept (item 7 asks which one).

1. **Windows time source and configuration.** We need to know where the server gets its time.
   - Why: The program never changes the clock. If the domain's time server has no external source, a person must set one before install (P188, P171).
   - Command:
     ```powershell
     w32tm /query /configuration
     w32tm /query /status
     w32tm /query /source
     ```
   - Send back: all three outputs in full.

2. **Which server holds the PDC emulator role.**
   - Why: The PDC emulator is the usual time reference in a domain. We must know if this server holds it and what its time source is (P172, P188).
   - Command (either one):
     ```powershell
     netdom query fsmo
     Get-ADDomain | Select-Object PDCEmulator
     ```
   - Send back: the output, and the name of the server that holds the role.

3. **Physical or virtual machine.**
   - Why: A virtual machine can take snapshots or time corrections from its host, which affects our backups and clock checks (P168).
   - Command:
     ```powershell
     Get-CimInstance Win32_ComputerSystem | Select-Object Manufacturer,Model
     ```
   - Send back: the Manufacturer and Model lines. If it is virtual, also tell us the hypervisor product (for example Hyper-V, VMware, or KVM) if you know it.

4. **Existing shadow copies and shadow storage.**
   - Why: Our backup uses a Volume Shadow Copy snapshot. We must not remove any shadow copy the client already relies on, and a size cap must be set for shadow storage on another drive (P175, RUNBOOK section 1).
   - Command:
     ```powershell
     vssadmin list shadows
     vssadmin list shadowstorage
     ```
   - Send back: both outputs in full. Also tell us if "Previous Versions" or any shadow copy schedule is in use.

5. **VSS writers health.**
   - Why: A failed writer can break snapshots. We need the current state before install (P175, RUNBOOK section 1).
   - Command:
     ```powershell
     vssadmin list writers
     ```
   - Send back: the full output. Tell us if any writer shows a state other than "Stable", or an error.

6. **Where the AD database and SYSVOL live.**
   - Why: Our program must stay away from the directory database and SYSVOL. We need to know which drive they are on, so we can avoid it when we place shadow storage (P168, P175).
   - Command:
     ```powershell
     Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Services\NTDS\Parameters' -Name 'DSA Database file','Database log files path'
     Get-SmbShare SYSVOL | Select-Object Name,Path
     ```
   - Send back: both outputs in full.

7. **Which drive holds the business data, and free space on each drive.**
   - Why: The data drive is chosen by the installer in the setup wizard on install day (P234); the client's answer tells us which one to choose. Shadow storage needs free space on a different drive (P172, P175, P123).
   - Command:
     ```powershell
     Get-PSDrive -PSProvider FileSystem | Select-Object Name,Root,@{n='UsedGB';e={[math]::Round($_.Used/1GB,1)}},@{n='FreeGB';e={[math]::Round($_.Free/1GB,1)}}
     ```
   - Send back: the output. Tell us which drive letter holds the business data.

8. **Long paths setting.**
   - Why: Long file paths can make copies fail. We need to know if long paths are enabled (P167). The installer will set `LongPathsEnabled=1` (P245, built on branch fix-install-hygiene, not merged yet). It is machine-wide, uninstall does not set it back, and a group policy set to Disabled would turn it off again. We tell the client.
   - Command:
     ```powershell
     Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\FileSystem' -Name LongPathsEnabled
     ```
   - Send back: the value. If the property does not exist, say so.

9. **Antivirus product and exclusions.**
   - Why: Antivirus can block or quarantine `aam.exe` or `rclone.exe`. We must know what is running, and whether exclusions are possible (RUNBOOK section 1).
   - Command:
     ```powershell
     Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct | Select-Object displayName
     Get-MpPreference | Select-Object -ExpandProperty ExclusionPath
     Get-MpPreference | Select-Object -ExpandProperty ExclusionProcess
     ```
   - Send back: the product name(s) and the two exclusion lists. If the Get-MpPreference lines fail, the product is not Microsoft Defender. Tell us the product name only.

10. **Outbound HTTPS and mail connections.**
    - Why: Email alerts go through Gmail, and cloud copies go to Google Cloud Storage. Both must be reachable from the server (RUNBOOK sections 3 and 4).
    - Command:
      ```powershell
      Test-NetConnection -ComputerName smtp.gmail.com -Port 587
      Test-NetConnection -ComputerName storage.googleapis.com -Port 443
      ```
    - Send back: the `TcpTestSucceeded` line for each. If either is False, tell us if a proxy or firewall is in place.

11. **Data moved into the top-level year-folder layout.**
    - Why: The client agreed to move the data into the top-level financial-year folder layout. The install happens only after that move (P167, P168).
    - Command (replace `<DATA_ROOT>`):
      ```powershell
      Get-ChildItem -LiteralPath '<DATA_ROOT>' -Directory | Select-Object Name
      ```
    - Send back: the list of top-level folder names. Then confirm in one line: "The data has been moved into the year-folder layout: yes or no." If it is not yet done, tell us the expected date.
    - Also send: the date of the move, who did it, and whether Tally (and any other program that uses the data) was opened after the move and works.

12. **Upload speed at the server.**
    - Why: The first upload of the data is big. The time it takes depends on the office link (P173). We plan the night and the office hours from this number.
    - Command: run a speed test at the server (for example speedtest.net in a browser on the server, or the client's own tool), at a quiet time.
    - Send back: the upload speed in Mbit/s (not download), and the time of the test. How long the 366 GB takes: about 81 hours at 10 Mbit/s, 16 hours at 50, 8 hours at 100 (the whole drive; only the current year's folder is the first upload).

13. **The client's NAS.**
    - Why: The second copy goes to the client's NAS. We need its model, how Windows reaches it and whether it is on at 23:00 (P228, proof 5).
    - Command (replace `<NAS>` with the NAS computer name or address):
      ```powershell
      Test-NetConnection -ComputerName <NAS> -Port 445
      Get-SmbConnection | Select-Object ServerName,ShareName,Dialect
      ```
    - Send back: the `TcpTestSucceeded` line; the SMB version (Dialect) if a connection is open (otherwise say none); the NAS make and model; the login the backup should use, written as `NASNAME\user` (the NAS computer name, then the account; never a bare name); whether the NAS is on at 23:00 every night; whether it can be woken over the network or shut down remotely (not needed at the pilot: it is left on).

## Pre-filled from the client report (June 2026)

Source: the client's own discovery report and D: listing, kept locally only (P236). Only generic facts and figures are written here, never names or addresses. The report was made in June 2026, so it is six months old: anything that can change (free space, updates, the move to year folders) must be asked again.

| Item | What the report already answers | What stays open |
|---|---|---|
| 1 Time source | Time zone is India. The Windows Time service is running. Outbound time (UDP 123) to two public time servers is open. The report's own clock check against the web "could not verify". | The server's actual time source and configuration (this is a domain controller: P188, P171). Run the three commands. |
| 2 PDC emulator | Not in the report. The server is a domain controller (a directory writer is present and Stable). | Does this server hold the PDC emulator role, and what is its time source. |
| 3 Physical or virtual | Not in the report. It shows 2 CPU cores and 128 GB RAM. | Physical or virtual, and the hypervisor. |
| 4 Shadow copies and shadow storage | Not in the report. The Volume Shadow Copy service was "stopped" when checked (normal: it starts on demand). | Existing shadow copies, existing shadow storage, any Previous Versions schedule. Where the new shadow storage goes is decided on install day (P175, below). |
| 5 VSS writers | 13 writers listed, all Stable, no error, including the SQL Server and directory writers. The report's own headline said "errors detected", which does not match its list. | Run again: the report is old and the headline contradicts the list. |
| 6 AD database and SYSVOL location | Not in the report. | Which drive holds them (to keep shadow storage away from it). |
| 7 Data drive and free space | Three drives. C: 419.3 GB total, 234.8 GB free. D: 418.4 GB total, 52.2 GB free, about 366 GB used (the data listing is of D:). E: 931.5 GB total, 657.5 GB free. | **Data drive: chosen by the installer in the wizard (P234)**; the client confirms D:. **Shadow storage placement (P175):** E: has the room, D: does not (about 52 GB free). It must be on a drive other than the data drive, and not on the drive with the AD database unless the client agrees. Settled on install day after items 4 and 6. Current free space (June figures are old). |
| 8 Long paths | The report files do not show the setting. P167 records it as disabled. The longest folder path on D: is 202 characters; none reaches 260, but file names are not known. | Run the command, confirm the value. |
| 9 Antivirus | Not in the report. | Product name and exclusion lists. Still fully open. |
| 10 Outbound connections | Internet works, DNS works, no system proxy. The Google storage host is reachable. Mail ports 587, 465 and 25 are open. | Nothing, unless the client has since changed the firewall. Re-run to be sure (two lines). |
| 11 Year-folder move | D: has 13 top-level folders and none is a year folder. Year-style names sit two or more levels down, and about 79% of the 433,719 files are under such a path. | **Has the move to top-level year folders (P173) happened?** Install waits for it. See `CLIENT_YEAR_FOLDERS_GUIDE.md`. Expected date. |
| 12 Upload speed | Not in the report. | Measured upload speed in Mbit/s at the server. |

Also from the report, useful for install day: Windows Server 2016 Datacenter, build 14393; no restart pending; PowerShell execution policy RemoteSigned; User Account Control on; Windows updates set to automatic (so an update restart at night is possible: ask the client to set restarts outside 23:00 to 06:00, P60); the last start was at about 01:30 at night (ask why: an update restart or a power-off); a SQL Server database engine is installed; Wake-on-LAN is on for the four network adapters of this server. That last fact is about the backup server, not the NAS: the NAS's own Wake-on-LAN is still unknown (proof 5).

Still fully open and not in the report: the NAS (which machine, its address, its Wake-on-LAN and shutdown settings), the Google project and bucket, the Gmail account, the people on the mail lists, the antivirus, how often the server is switched off.

## Closing note

Nothing in these commands changes the server. Each command reads settings, lists or network reachability only. Please do not run any command that is not on this list. If a command returns an error, copy the error text and send it back. Do not try to fix it yourself.
