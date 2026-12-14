NAS PREPARATION FOR AAM BACKUP - WHICH FILE DO I RUN?

Copy this whole folder (nas) to the PC that is the NAS. Run ONE file, on the NAS PC.
Run it from a local disk of the NAS PC or from a pen drive. Do NOT run it from a network share or a
mapped network drive: the file stops and tells you to copy the folder first.
Right-click the file and choose "Run as administrator".
Do not run nas_common.cmd by itself. The four files below use it. They also use nas_net.vbs (a helper
for the network card and the rights). Copy the whole folder.

  Windows on the NAS PC                                   File to run
  ------------------------------------------------------  ----------------------------------------------
  Windows Server 2008 or Windows Server 2008 R2           NAS - Windows Server 2008 and 2008 R2.cmd
  Windows Server 2012, 2012 R2, 2016, 2019 or 2022        NAS - Windows Server 2012 to 2022.cmd
  Windows 7, Windows 8 or Windows 8.1 (not a server)      NAS - Windows 7 and 8.cmd
  Windows 10 or Windows 11 (not a server)                 NAS - Windows 10 and 11.cmd

How to see your Windows version: press the Windows key and R together, type winver and press Enter.

If you run the wrong file, it stops before it changes anything. It tells you which file to run.
Windows XP and Windows Server 2003 are not supported (they have no SMB2). A domain controller is
not allowed as the NAS.
Windows 7, Windows 8 and Windows Server 2008 get no more security updates from Microsoft.
Use a newer Windows for the NAS if you can.

The file asks for a login name (default aambackup), a share name, a folder and the IP address of
the main server. Windows asks for the password and hides it. It also asks two optional questions
(the default is N for both):

  "Will AAM Backup turn this NAS on by itself?"   Y: Wake-on-LAN readiness
  "Will AAM Backup shut this NAS down after its backup?"   Y: remote shutdown readiness

At the end the file prints a block "Type these in the AAM Backup installer" and saves the same lines
(never the password) in the text file "AAM NAS values.txt". The file is written in the SAME folder as
the file you double-clicked (the NAS folder of the kit). An old file of that name is replaced. If that
folder is read-only (for example a write-protected pen drive), the file goes to the Desktop and the
window says so. The installer can read this file to fill in the NAS fields. Format: ASCII, one
"Label: value" per line:
  NAS Path, NAS User, NAS Password (a note, never the password), NAS Turns On By Itself (Yes or No),
  NAS MAC Address, NAS Broadcast Address, NAS IP Address, NAS Shuts Down After Backup (Yes or No).

Run this file from the AAM Support Kit folder on a pen drive, or from a copy of the NAS folder on the
local disk of the NAS PC (never from a network share). Bring AAM NAS values.txt back to the kit folder
on the main server, in the NAS folder. Drag it with the mouse. Do not use Copy and Paste: AAM Cloud
Setup may have the app password on the clipboard, and Copy replaces it.

CLEAN UP after the install: delete AAM NAS values.txt, AAM Cloud values.txt, the key file and
NAS Prepare.log from the pen drive and from the kit folder (the kit has "CLEAN UP.cmd" for this).
These files hold the names of this client. An old values file must not reach the next client.

  Installer page "NAS (Optional)"
    NAS Path      \\PC-NAME\share      (also the NAS IP address, if the name is not found)
    NAS User      PC-NAME\user
    NAS Password  the password you typed
    Tick box "Shut The NAS Down After Its Backup"   tick it if you answered Y to the shutdown question
  Installer page "NAS Wake-Up (Optional)"   (shown only when NAS Path is not empty)
    NAS MAC Address     the MAC address of the network card that has the NAS IP address
    NAS Broadcast Address   the last address of that network, worked out from the IP address and the mask
    Leave both empty if you answered N to the wake question.
    Tick box "Shut Down The NAS Now To Do This Test"   tick it only when you want to test the shutdown:
    the NAS turns off. It works only if "Shut The NAS Down After Its Backup" is ticked.

WAKE-ON-LAN (answer Y to the first question)
  The file cannot change the driver of the network card or the BIOS. It prints the steps:
  1. Device Manager (devmgmt.msc), Network adapters, the card, Power Management tab: tick
     "Allow this device to wake the computer" and "Only allow a magic packet to wake the computer".
     Advanced tab: "Wake on Magic Packet" = Enabled ("Shutdown Wake-On-Lan" = Enabled if you see it).
  2. BIOS or UEFI: turn on Wake on LAN (Power On By PCI-E). Turn off ErP, EuP and Deep Sleep.
  3. Use a network cable. The switch or router must stay on.
  4. Windows 8 and later: Fast startup must be off, or the PC does not wake from a full shutdown.
     The file asks if it may turn it off (registry value HiberbootEnabled = 0; Hibernate is not changed).
     By hand: Control Panel, Power Options, Choose what the power buttons do, Change settings that are
     currently unavailable, clear "Turn on fast startup". Or: powercfg /h off.

REMOTE SHUTDOWN (answer Y to the second question)
  The main server runs shutdown.exe /m \\NAS /s /t 60 /f with the NAS User and password of the installer.
  The NAS accepts this only if that user has the user right "Force shutdown from a remote system"
  (SeRemoteShutdownPrivilege). The file gives this ONE right to the backup user (secedit, user rights
  area only). The user does not become an administrator. A UAC remote restriction only changes the token
  of administrator accounts, so it does not matter for this normal user.
  The remote shutdown call goes to the program wininit.exe by RPC. The file adds two inbound rules
  ("AAM Backup NAS Shutdown RPC-EP-In" and "AAM Backup NAS Shutdown RPC-In"): the program wininit.exe,
  the RPC endpoint mapper and RPC ports, Private and Domain networks only, never Public, remote address
  = the main server IP (LocalSubnet if you gave none). They copy the Windows rule group "Remote Shutdown".
  On a PC in a domain, a group policy can replace the local user right. Then ask the domain
  administrator to give the right to the backup user in the policy.
