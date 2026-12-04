# Follow-up survey for the server's IT contact (before AAM Backup v1 install)

Decision basis: P172 (survey goes to the client before install), P168 (the server is a production domain controller), P188 (one read-only clock rule on every server).

## Purpose

We will install AAM Backup version 1 on the server. Before we do, we need to know a few things about the server, its clock, its shadow copies and its disks. Every command below is **read-only**. Please run them in an **elevated PowerShell** (right-click PowerShell and choose "Run as administrator"). Please copy the output and send it back, or send a screenshot if the output is long.

Nothing in these commands changes the server. They only read settings and lists.

## Items

Replace `<DATA_ROOT>` with the folder where the business data is kept, if asked in item 9.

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
   - Why: The client's data drive must be confirmed before we set the source drive in the program's config. Shadow storage needs free space on a different drive (P172, P175, P123).
   - Command:
     ```powershell
     Get-PSDrive -PSProvider FileSystem | Select-Object Name,Root,@{n='UsedGB';e={[math]::Round($_.Used/1GB,1)}},@{n='FreeGB';e={[math]::Round($_.Free/1GB,1)}}
     ```
   - Send back: the output. Tell us which drive letter holds the business data.

8. **Long paths setting.**
   - Why: Long file paths can make copies fail. We need to know if long paths are enabled (P167).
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

## Closing note

Nothing in these commands changes the server. Each command reads settings, lists or network reachability only. Please do not run any command that is not on this list. If a command returns an error, copy the error text and send it back. Do not try to fix it yourself.
