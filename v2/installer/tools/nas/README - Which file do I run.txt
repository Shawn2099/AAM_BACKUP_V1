NAS PREPARATION FOR AAM BACKUP - WHICH FILE DO I RUN?

Copy this whole folder (nas) to the PC that is the NAS. Run ONE file, on the NAS PC.
Right-click the file and choose "Run as administrator".
Do not run nas_common.cmd by itself. The four files below use it.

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
the main server. Windows asks for the password and hides it. At the end the file shows the three
values to type on the NAS page of AAM Backup Setup.
