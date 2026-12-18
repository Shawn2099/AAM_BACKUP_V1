@echo off
rem =======================================================================
rem Shared steps of the NAS preparation for AAM Backup. Do NOT run this file by itself.
rem Run the file for your Windows version: see "README - Which file do I run.txt".
rem The four files "NAS - ....cmd" set FAMILY and TOPFILE, then call this file.
rem
rem This is a plain batch file. It does not need PowerShell. It uses only tools that are
rem built into Windows Server 2008, Vista, Windows 7 and every newer Windows: net, icacls,
rem netsh, reg, sc, cscript. Windows XP and Windows Server 2003 have no SMB2: it stops.
rem
rem What it does, and nothing else:
rem   0. Checks that you run the right file for this Windows version. If not, it stops first.
rem   1. Checks the SMB2 protocol and the Server service. It never turns SMB1 on.
rem   2. Makes (or updates) one local user. You type the user name (default aambackup).
rem      Windows itself asks you for the password and hides it. The password does not pass
rem      through these files. It is never a default and it is never printed, logged or saved.
rem   3. Makes (or checks) the folder. Only that user (Modify), Administrators and SYSTEM have rights.
rem   4. Shares the folder. Only that user can change files (share right CHANGE). Everyone has none.
rem   5. Adds one firewall rule: TCP 445 in, on Private and Domain networks only, never on Public.
rem   6. Optional, only if you answer Y: Wake-on-LAN readiness (steps for the network card and the BIOS,
rem      Fast startup off), and remote shutdown readiness (the right "Force shutdown from a remote
rem      system" for the backup user only, and one narrow firewall rule for the main server only).
rem Then it shows every value to type in AAM Backup Setup: NAS Path, NAS User, NAS Password, the MAC
rem address and the broadcast address of this PC, and which tick boxes to use. It also saves them
rem (never the password) in the text file "AAM NAS values.txt" next to the log.
rem You can run it again at any time. It does not make anything twice.
rem
rem Preview mode (changes nothing, no administrator): "NAS - ....cmd" /preview [serverip] [logfile]
rem   (without a logfile, the log and the values file go to %TEMP%, not into this folder)
rem   shows the network card, the Wake-on-LAN steps and the value block for a sample user and share.
rem Test mode (our own tests only):
rem   "NAS - ....cmd" /selftest user share folder serverip logfile
rem It asks no questions and does not elevate. For a new user it reads the password from the
rem environment variable AAM_NAS_SELFTEST_PW. Normal mode has no password parameter.
rem The optional answers come from AAM_NAS_SELFTEST_WOL, AAM_NAS_SELFTEST_SHUT and AAM_NAS_SELFTEST_FAST
rem (Y for yes; anything else is no).
rem =======================================================================
setlocal EnableExtensions DisableDelayedExpansion

rem ---------- Where does this run from? Not from a network share, and not from a folder with ! in its name ----------
rem (cmd cannot use a UNC path as its folder, and a mapped network drive can drop out in the middle of the run.)
set "AAMQUIET=0"
if /i "%~1"=="/selftest" set "AAMQUIET=1"
if /i "%~1"=="/preview" set "AAMQUIET=1"
set "AAMWHERE=%~dp0"
set "AAMBAD="
if "%AAMWHERE:~0,2%"=="\\" set "AAMBAD=NET"
if not defined AAMBAD (
    net use "%~d0" >nul 2>&1
    if not errorlevel 1 set "AAMBAD=NET"
)
if not defined AAMBAD if not "%AAMWHERE:!=%"=="%AAMWHERE%" set "AAMBAD=BANG"
if defined AAMBAD (
    echo.
    if "%AAMBAD%"=="NET" (
        echo [FAILED] This file runs from a network share or a network drive.
        echo          Fix: Copy the NAS folder to this PC's disk or a pen drive, then run it from there.
    ) else (
        echo [FAILED] The path of this file has a ! in it.
        echo          Fix: Move the kit to a folder without ! in its name.
    )
    if "%AAMQUIET%"=="0" pause
    exit /b 3
)
setlocal EnableDelayedExpansion

if not defined TOPFILE set "TOPFILE=%~f0"
if not defined FAMILY set "FAMILY=NONE"
set "SELF=!TOPFILE!"
for %%t in ("!TOPFILE!") do set "TOPDIR=%%~dpt"
set "LOG=!TOPDIR!NAS Prepare.log"
set "FAILS=0"
set "SELFTEST=0"
set "FULLNAME=AAM Backup"
set "RULE=AAM Backup NAS SMB-In"
set "U="
set "S="
set "F="
set "IP="
set "VBS=%TEMP%\aam_nas_user.vbs"
set "CHK=%TEMP%\aam_nas_check.txt"
set "EV=%TEMP%\aam_nas_elevate.vbs"
set "NETVBS=%~dp0nas_net.vbs"
set "WANTWOL=N"
set "WANTSHUT=N"
set "NMAC="
set "NIP="
set "NMASK="
set "NBC="
set "NDESC="
set "NHOW="
set "SHUTOK=-"
set "SHUTFW=-"

if /i "%~1"=="/selftest" (
    set "SELFTEST=1"
    set "U=%~2"
    set "S=%~3"
    set "F=%~4"
    set "IP=%~5"
    if not "%~6"=="" set "LOG=%~6"
)
set "PREVIEW=0"
if /i "%~1"=="/preview" (
    set "SELFTEST=1"
    set "PREVIEW=1"
    set "U=aambackup"
    set "S=aam_backup"
    set "IP=%~2"
    if "%~2"=="" set "IP=LocalSubnet"
    rem No log argument: the log (and the values file next to it) go to TEMP, never into the kit folder.
    set "LOG=%TEMP%\NAS Prepare.log"
    if not "%~3"=="" set "LOG=%~3"
)
(>>"!LOG!" echo Start) 2>nul || set "LOG=%TEMP%\NAS Prepare.log"
>>"!LOG!" echo ---- Start %DATE% %TIME% on %COMPUTERNAME%. File family !FAMILY!.

echo.
echo === Prepare this PC as the NAS for AAM Backup ===

rem ---------- 0. Which Windows is this? Stop before any change if it is the wrong file ----------
set "VMAJ=99"
set "VMIN=0"
set "BUILD=0"
set "VERTXT="
for /f "tokens=2 delims=[" %%a in ('ver') do set "VERTXT=%%a"
if defined VERTXT for /f "tokens=2,3,4 delims=. " %%a in ("!VERTXT!") do (
    set "VMAJ=%%a"
    set "VMIN=%%b"
    set "BUILD=%%c"
)
set "BUILD=!BUILD:]=!"
set "PNAME=Windows"
for /f "tokens=2,*" %%a in ('reg query "HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion" /v ProductName 2^>nul ^| "%SystemRoot%\System32\find.exe" "ProductName"') do set "PNAME=%%b"
set "PTYPE=WinNT"
for /f "tokens=2,*" %%a in ('reg query "HKLM\SYSTEM\CurrentControlSet\Control\ProductOptions" /v ProductType 2^>nul ^| "%SystemRoot%\System32\find.exe" "ProductType"') do set "PTYPE=%%b"
if !VMAJ! EQU 10 if !BUILD! GEQ 22000 set "PNAME=!PNAME:Windows 10=Windows 11!"
>>"!LOG!" echo Windows !VMAJ!.!VMIN! build !BUILD!. Product !PNAME!. Type !PTYPE!.

if !VMAJ! LSS 6 (
    call :stopearly "This PC is !PNAME! (version !VMAJ!.!VMIN!). It has no SMB2. AAM Backup cannot use it as the NAS." "Use a PC with Windows Server 2008 or newer, or Windows Vista or newer, as the NAS. No file of this set works on this PC."
    goto :end
)
if /i "!PTYPE!"=="LanmanNT" (
    call :stopearly "This PC is a domain controller (!PNAME!). A domain controller has no local users." "Use another PC as the NAS. Do not use a domain controller."
    goto :end
)
set "WANT=CLI10"
if /i "!PTYPE!"=="WinNT" (
    if !VMAJ! EQU 6 set "WANT=CLI78"
) else (
    set "WANT=SRV12"
    if !VMAJ! EQU 6 if !VMIN! LEQ 1 set "WANT=SRV08"
)
set "WANTNAME=NAS - Windows 10 and 11.cmd"
if "!WANT!"=="CLI78" set "WANTNAME=NAS - Windows 7 and 8.cmd"
if "!WANT!"=="SRV12" set "WANTNAME=NAS - Windows Server 2012 to 2022.cmd"
if "!WANT!"=="SRV08" set "WANTNAME=NAS - Windows Server 2008 and 2008 R2.cmd"
if not "!WANT!"=="!FAMILY!" (
    call :stopearly "This PC is !PNAME!. Close this window and run '!WANTNAME!'." "Nothing was changed. See README - Which file do I run.txt."
    goto :end
)
call :ok "Windows: !PNAME! (version !VMAJ!.!VMIN!, build !BUILD!). This is the right file for it."
if "!VMAJ!.!VMIN!"=="6.0" call :note "This Windows version has SMB 2.0 only. It is allowed. A newer Windows version is better."
if "!FAMILY!"=="CLI78" call :note "A Home edition can share a folder. A client Windows allows 20 connections at the same time. One main server needs only a few."
if "!FAMILY!"=="CLI10" call :note "A Home edition can share a folder. A client Windows allows 20 connections at the same time. One main server needs only a few."
if "!FAMILY!"=="SRV12" call :note "On a server the network is usually Domain. The File Server role is not needed. The Server service must run (this file checks it)."
if "!FAMILY!"=="SRV08" call :note "On a server the network is usually Domain. The File Server role is not needed. The Server service must run (this file checks it)."

set "NETFIX=Change the network to Private. Windows 10 and 11: Settings, Network and Internet, Properties of the connection, Network profile: Private."
if "!FAMILY!"=="CLI78" set "NETFIX=Change the network to Private or Work. Windows 7: Network and Sharing Center, click Public network, choose Work network. Windows 8 and 8.1: PC settings, Network, the connection, turn on Find devices and content."
if "!FAMILY!"=="SRV08" set "NETFIX=Change the network to Work or Domain. Network and Sharing Center, click Public network, choose Work network. A server in a domain is usually on the Domain network: check that this PC can reach its domain controller."
if "!FAMILY!"=="SRV12" set "NETFIX=Change the network to Private or Domain. Open PowerShell as administrator and run Get-NetConnectionProfile, then run Set-NetConnectionProfile -InterfaceAlias NAME -NetworkCategory Private with the name from the first command. A server in a domain is usually on the Domain network: check that this PC can reach its domain controller."

rem ---------- preview mode: changes nothing, needs no administrator (our own tests, and a quick look) ----------
if "!PREVIEW!"=="1" (
    set "UFULL=%COMPUTERNAME%\!U!"
    call :setvalues
    if /i "!AAM_NAS_SELFTEST_WOL!"=="Y" set "WANTWOL=Y"
    if /i "!AAM_NAS_SELFTEST_SHUT!"=="Y" set "WANTSHUT=Y"
    call :netinfo
    if "!WANTWOL!"=="Y" call :wolsteps
    call :values
    echo PREVIEW MAC=!NMAC! IP=!NIP! MASK=!NMASK! BCAST=!NBC!
    goto :end
)

rem ---------- administrator check, interactive mode ----------
call :isadmin
set "ISADMIN=!errorlevel!"
if "!SELFTEST!"=="0" if not "!ISADMIN!"=="0" goto :elevate

set "SMB2OFF=0"
reg query "HKLM\SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters" /v SMB2 2>nul | findstr /r /c:"0x0$" >nul && set "SMB2OFF=1"
if "!SMB2OFF!"=="1" (
    call :fail "SMB2 is turned off on this PC (registry value SMB2 is 0). AAM Backup cannot connect without SMB2." "Set the registry value SMB2 to 1 in HKLM\SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters, restart this PC and run this file again. Do not turn on SMB1."
) else (
    call :ok "SMB2 is on. This file does not change SMB1."
)
sc query lanmanserver | "%SystemRoot%\System32\find.exe" "RUNNING" >nul
if errorlevel 1 (
    if "!ISADMIN!"=="0" (
        net start server >nul 2>&1
        if errorlevel 1 (call :fail "The Server service does not run and it cannot start." "Start the service named Server in Services, then run this file again.") else call :ok "The Server service was stopped. It is started now."
    ) else call :note "The Server service does not run."
) else (
    call :ok "The Server service is running."
)

rem ---------- 2. Questions ----------
echo.
if "!SELFTEST!"=="0" (
    if "!U!"=="" (
        echo The account is named "AAM Backup" ^(its Full Name^). A space in a login name causes quoting
        echo trouble in SMB logins ^(NAS\AAM Backup^). So the login name has no space. Default: aambackup.
    )
)
:askuser
if "!U!"=="" if "!SELFTEST!"=="0" (
    set "U=aambackup"
    set /p "U=Login name of the backup user [aambackup]: "
)
call :checkuser
if errorlevel 1 (
    if "!SELFTEST!"=="1" goto :end
    set /a FAILS-=1
    set "U="
    goto :askuser
)
:askshare
if "!S!"=="" if "!SELFTEST!"=="0" (
    set "S=aam_backup"
    set /p "S=Name of the shared folder [aam_backup]: "
)
call :checkshare
if errorlevel 1 (
    if "!SELFTEST!"=="1" goto :end
    set /a FAILS-=1
    set "S="
    goto :askshare
)
:askfolder
if "!F!"=="" if "!SELFTEST!"=="0" (
    echo The folder must be new or empty, or one that you already use for AAM Backup.
    set /p "F=Folder to share (for example D:\aam_backup): "
)
call :checkfolder
if errorlevel 1 (
    if "!SELFTEST!"=="1" goto :end
    set /a FAILS-=1
    set "F="
    goto :askfolder
)
:askip
if "!IP!"=="" if "!SELFTEST!"=="0" (
    echo The firewall opens port 445 only for the main server. Type its IP address,
    echo or press Enter for LocalSubnet ^(every PC in this network^).
    set "IP=LocalSubnet"
    set /p "IP=IP address of the main server [LocalSubnet]: "
)
if "!IP!"=="" set "IP=LocalSubnet"
call :checkip
if errorlevel 1 (
    if "!SELFTEST!"=="1" goto :end
    set /a FAILS-=1
    set "IP="
    goto :askip
)
>>"!LOG!" echo User !U!. Share !S!. Folder !F!. Server IP !IP!.
set "UFULL=%COMPUTERNAME%\!U!"
call :setvalues

rem ---------- optional questions ----------
if "!SELFTEST!"=="1" (
    if /i "!AAM_NAS_SELFTEST_WOL!"=="Y" set "WANTWOL=Y"
    if /i "!AAM_NAS_SELFTEST_SHUT!"=="Y" set "WANTSHUT=Y"
) else (
    echo.
    echo Two optional questions. If you are not sure, answer N. You can run this file again later.
    call :askyn "Will AAM Backup turn this NAS on by itself?" N
    if not errorlevel 1 set "WANTWOL=Y"
    call :askyn "Will AAM Backup shut this NAS down after its backup?" N
    if not errorlevel 1 set "WANTSHUT=Y"
)
>>"!LOG!" echo Wake-on-LAN readiness !WANTWOL!. Remote shutdown readiness !WANTSHUT!.

rem ---------- checks that change nothing ----------
set "SHARE_SAME=0"
net share "!S!" >nul 2>&1
if not errorlevel 1 (
    set "SPATH="
    for /f "tokens=1,* delims= " %%a in ('net share "!S!" 2^>nul ^| "%SystemRoot%\System32\find.exe" /i "!F!"') do set "SPATH=%%b"
    if /i "!SPATH!"=="!F!" (
        set "SHARE_SAME=1"
    ) else (
        call :fail "A share named !S! exists, and it points to another folder or its folder could not be read." "Use another share name, or delete that share by hand if you do not need it: net share NAME /delete. This file does not change it."
        goto :end
    )
)
if exist "!F!\" (
    dir /b /a "!F!" 2>nul | findstr "^" >nul
    if not errorlevel 1 if "!SHARE_SAME!"=="0" (
        call :note "The folder is not empty."
        echo AAM Backup must have a folder of its own. Other data in it is at risk, and the backup user could change it.
        call :askyn "Use this folder anyway?" N
        if errorlevel 1 (
            call :fail "The folder is not empty and it is not used for AAM Backup." "Use a new or empty folder, then run this file again."
            goto :end
        )
    )
)

rem ---------- administrator check, test mode ----------
if not "!ISADMIN!"=="0" (
    call :fail "This file needs an administrator." "Right-click the file and choose Run as administrator."
    goto :end
)

rem ---------- 3. The user ----------
call :writevbs
net localgroup "!U!" >nul 2>&1
if not errorlevel 1 (
    call :fail "!U! is the name of a group, not a user." "Run this file again and use another login name."
    goto :end
)
set "UEXISTS=0"
net user "!U!" >nul 2>&1
if not errorlevel 1 set "UEXISTS=1"
if "!UEXISTS!"=="0" goto :newuser

set "UFN="
for /f "tokens=1,* delims==" %%a in ('cscript //nologo "!VBS!" get "!U!"') do if "%%a"=="FULLNAME" set "UFN=%%b"
if /i not "!UFN!"=="!FULLNAME!" (
    call :note "The user !U! exists, and this file did not make it. Its Full Name is not AAM Backup."
    call :askyn "Use this account for AAM Backup? This file changes its settings." N
    if errorlevel 1 (
        call :fail "The user !U! exists and it is not an AAM Backup account." "Run this file again and use another login name."
        goto :end
    )
)
set "PWCHANGED=0"
call :askyn "The user !U! exists. Change the password?" N
if not errorlevel 1 (
    echo Windows asks for the new password now. It does not show it. Type it twice.
    net user "!U!" *
    if errorlevel 1 (
        call :fail "The password was not changed." "Run this file again. Type the same password twice. Use a password that follows the password rules of this PC."
        goto :end
    )
    set "PWCHANGED=1"
)
net user "!U!" /fullname:"!FULLNAME!" /comment:"AAM Backup NAS user" /passwordchg:no /expires:never /active:yes >nul
if errorlevel 1 (
    call :fail "The settings of the user !U! could not be changed." "Check that you are an administrator and run this file again."
    goto :end
)
if "!PWCHANGED!"=="1" (call :useropts "The user !U! exists. The password is changed.") else call :useropts "The user !U! exists. The password is not changed."
if errorlevel 1 goto :end
goto :afteruser

:newuser
if "!SELFTEST!"=="1" (
    if "!AAM_NAS_SELFTEST_PW!"=="" (
        call :fail "Test mode needs the environment variable AAM_NAS_SELFTEST_PW for a new user." "Set it, then run the test again."
        goto :end
    )
    net user "!U!" "!AAM_NAS_SELFTEST_PW!" /add /fullname:"!FULLNAME!" /comment:"AAM Backup NAS user" /passwordchg:no /expires:never /active:yes >nul 2>&1
) else (
    echo.
    echo Windows asks for the password of the new user now. It does not show it. Type it twice.
    echo Use 10 characters or more. You type the same password again in AAM Backup Setup.
    echo If Windows says the password is longer than 14 characters, type Y and press Enter.
    net user "!U!" * /add /fullname:"!FULLNAME!" /comment:"AAM Backup NAS user" /passwordchg:no /expires:never /active:yes
)
if errorlevel 1 (
    call :fail "The user !U! was not made. The two passwords were not the same, or the password does not follow the password rules of this PC." "Run this file again. Type the same password twice. Use a longer password with upper and lower case letters, digits and a symbol."
    goto :end
)
call :useropts "The user !UFULL! is made. Full Name: AAM Backup. The user cannot change the password."
if errorlevel 1 goto :end
:afteruser

rem ---------- 4. The folder and its NTFS rights ----------
if not exist "!F!\" mkdir "!F!" 2>nul
if not exist "!F!\" (
    call :fail "The folder !F! could not be made." "Check the drive letter and run this file again."
    goto :end
)
set "ICACLS=%SystemRoot%\System32\icacls.exe"
rem Grant first, then cut the inheritance, then remove Users, Everyone and Authenticated Users rights.
"!ICACLS!" "!F!" /grant:r "!UFULL!:(OI)(CI)M" "*S-1-5-32-544:(OI)(CI)F" "*S-1-5-18:(OI)(CI)F" >nul
if errorlevel 1 goto :aclfail
"!ICACLS!" "!F!" /inheritance:r >nul
if errorlevel 1 goto :aclfail
"!ICACLS!" "!F!" /remove:g "*S-1-5-32-545" "*S-1-1-0" "*S-1-5-11" >nul
if errorlevel 1 goto :aclfail
"!ICACLS!" "!F!" > "%TEMP%\aam_nas_acl.txt"
"%SystemRoot%\System32\find.exe" "(I)" "%TEMP%\aam_nas_acl.txt" >nul
if not errorlevel 1 goto :aclbad
"%SystemRoot%\System32\find.exe" /i "Everyone" "%TEMP%\aam_nas_acl.txt" >nul
if not errorlevel 1 goto :aclbad
"%SystemRoot%\System32\find.exe" /i "BUILTIN\Users" "%TEMP%\aam_nas_acl.txt" >nul
if not errorlevel 1 goto :aclbad
"%SystemRoot%\System32\find.exe" /i "Authenticated Users" "%TEMP%\aam_nas_acl.txt" >nul
if not errorlevel 1 goto :aclbad
"%SystemRoot%\System32\find.exe" /i "!UFULL!:(OI)(CI)(M)" "%TEMP%\aam_nas_acl.txt" >nul
if errorlevel 1 goto :aclbad
del "%TEMP%\aam_nas_acl.txt" >nul 2>&1
call :ok "Folder !F!: !UFULL! has Modify on the folder itself. The folder has no inherited entry and no entry for Everyone, Users or Authenticated Users. Administrators and SYSTEM were given Full control. Files and folders that were already inside keep their own rights: they were not checked."
goto :aclend
:aclfail
call :fail "The folder rights could not be set." "Check that the drive uses NTFS (not FAT) and that you are an administrator. Then run this file again."
goto :end
:aclbad
call :fail "The rights on the folder are not as planned." "Remove the other rights by hand (right-click the folder, Properties, Security), or use a new folder, then run this file again."
del "%TEMP%\aam_nas_acl.txt" >nul 2>&1
:aclend

rem ---------- 5. The share ----------
if "!SHARE_SAME!"=="1" (
    net share "!S!" /delete /y >nul 2>&1
    if errorlevel 1 (
        call :fail "The old share !S! could not be removed." "Delete it by hand: net share !S! /delete. Then run this file again."
        goto :firewall
    )
)
net share "!S!=!F!" /GRANT:"!UFULL!",CHANGE /REMARK:"AAM Backup" /CACHE:None >nul 2>&1
if errorlevel 1 (
    call :fail "The share could not be made." "Check that the name is free and that you are an administrator. Then run this file again."
    goto :firewall
)
net share "!S!" > "%TEMP%\aam_nas_share.txt" 2>&1
set "SHBAD=0"
"%SystemRoot%\System32\find.exe" /i "!UFULL!" "%TEMP%\aam_nas_share.txt" >nul
if errorlevel 1 set "SHBAD=1"
"%SystemRoot%\System32\find.exe" /i "Everyone" "%TEMP%\aam_nas_share.txt" >nul
if not errorlevel 1 set "SHBAD=1"
del "%TEMP%\aam_nas_share.txt" >nul 2>&1
if "!SHBAD!"=="1" (
    net share "!S!" /delete /y >nul 2>&1
    call :fail "The share does not have the planned access. It was removed." "Run this file again. If it fails again, make the share by hand: only the backup user, with Change."
) else (
    call :ok "Folder !F! is shared as \\%COMPUTERNAME%\!S!. Only !UFULL! has access (Change). Everyone has no right."
)

rem ---------- 6. Firewall and network profile ----------
:firewall
netsh advfirewall show currentprofile 2>nul | "%SystemRoot%\System32\find.exe" /i "Public" >nul
if not errorlevel 1 (
    call :fail "The network of this PC is Public. File sharing must not be open on a Public network, so port 445 is not opened for it." "!NETFIX! Then run this file again."
) else (
    call :ok "The active network is not Public."
)
netsh advfirewall firewall delete rule name="!RULE!" >nul 2>&1
netsh advfirewall firewall add rule name="!RULE!" dir=in action=allow protocol=TCP localport=445 profile=private,domain remoteip=!IP! enable=yes >nul 2>&1
if errorlevel 1 (
    call :fail "The firewall rule could not be made." "Start the service Windows Firewall, check the IP address, then run this file again. If another firewall program is in use, open TCP 445 in that program for the main server only."
    goto :result
)
netsh advfirewall firewall show rule name="!RULE!" verbose > "%TEMP%\aam_nas_fw.txt" 2>&1
"%SystemRoot%\System32\find.exe" /i "Private" "%TEMP%\aam_nas_fw.txt" >nul
set "FWBAD=!errorlevel!"
"%SystemRoot%\System32\find.exe" /i "Public" "%TEMP%\aam_nas_fw.txt" >nul
if not errorlevel 1 set "FWBAD=1"
del "%TEMP%\aam_nas_fw.txt" >nul 2>&1
if "!FWBAD!"=="0" (
    call :ok "Firewall rule !RULE!: TCP 445 in, for !IP!, on Private and Domain networks only (not Public)."
) else (
    call :fail "The firewall rule is not as planned." "Delete the rule by hand and run this file again."
)

rem ---------- 7. The network card (always: the values need it) ----------
call :netinfo

rem ---------- 8. Wake-on-LAN readiness (only if you answered Y) ----------
if "!WANTWOL!"=="Y" call :wolsteps

rem ---------- 9. Remote shutdown readiness (only if you answered Y) ----------
if "!WANTSHUT!"=="Y" call :shutsteps

rem ---------- 10. Result ----------
:result
echo.
if not "!FAILS!"=="0" (
    echo Not finished: !FAILS! step^(s^) failed. Read the fix lines above. Then run this file again. It is safe to run it again.
    goto :end
)
echo Done.
call :values
>>"!LOG!" echo NAS Path \\%COMPUTERNAME%\!S!  NAS User !UFULL!  NAS Password: not logged. MAC !NMAC!  Broadcast !NBC!.
goto :end

:end
del "!VBS!" >nul 2>&1
del "!CHK!" >nul 2>&1
>>"!LOG!" echo ---- End. Failed steps: !FAILS!
set "RC=0"
if not "!FAILS!"=="0" set "RC=1"
if "!STOPEARLY!"=="1" set "RC=3"
if "!SELFTEST!"=="1" exit /b !RC!
echo.
pause
exit /b !RC!

rem ---------- elevation without PowerShell ----------
:elevate
if "!SELFTEST!"=="1" exit /b 2
echo This file needs an administrator. Windows asks you now. Choose Yes.
>"!EV!" echo Set sh = CreateObject("Shell.Application")
>>"!EV!" echo q = Chr(34)
>>"!EV!" echo sh.ShellExecute "cmd.exe", "/c " ^& q ^& q ^& WScript.Arguments(0) ^& q ^& q, "", "runas", 1
cscript //nologo "!EV!" "!SELF!"
del "!EV!" >nul 2>&1
echo If no new window opened, close this window, right-click the file and choose Run as administrator.
pause
exit /b 0

rem ---------- subroutines ----------
:isadmin
fsutil dirty query %SystemDrive% >nul 2>&1
if not errorlevel 1 exit /b 0
net session >nul 2>&1
if not errorlevel 1 exit /b 0
exit /b 1

:stopearly
set /a FAILS+=1
set "STOPEARLY=1"
echo [FAILED] %~1
echo          Fix: %~2
>>"!LOG!" echo [STOPPED] %~1  %~2
exit /b 0

:ok
echo [OK] %~1
>>"!LOG!" echo [OK] %~1
exit /b 0

:note
echo [NOTE] %~1
>>"!LOG!" echo [NOTE] %~1
exit /b 0

:fail
set /a FAILS+=1
echo [FAILED] %~1
echo          Fix: %~2
>>"!LOG!" echo [FAILED] %~1  Fix: %~2
exit /b 0

:askyn
rem %1 = question, %2 = default (Y or N). Returns errorlevel 0 for yes, 1 for no.
if "!SELFTEST!"=="1" (if /i "%~2"=="Y" (exit /b 0) else exit /b 1)
:askyn2
set "YN=%~2"
set /p "YN=%~1 [Y/N, default %~2]: "
if /i "!YN!"=="Y" exit /b 0
if /i "!YN!"=="N" exit /b 1
echo Type Y or N.
goto :askyn2

:checkuser
rem The value is checked from a file, never through a pipe: a pipe runs its left side in a new cmd, which runs
rem the text after a typed & (or expands a typed %%) as a command. A typed D:\Tally & Data must just be refused (P312).
rem A findstr line with ^ in its pattern names the file as %%CHK%%: on a line with a ! the ^ would be removed.
>"!CHK!" echo(!U!
findstr /r /c:"^[A-Za-z0-9._-][A-Za-z0-9._-]*$" "%CHK%" >nul
if errorlevel 1 goto :baduser
if not "!U:~20,1!"=="" goto :baduser
findstr /r /c:"^\.*$" "%CHK%" >nul
if not errorlevel 1 goto :baduser
for %%r in (administrator guest system users administrators everyone defaultaccount krbtgt none) do if /i "!U!"=="%%r" (
    call :fail "The name !U! is a Windows name already. This file must not change it." "Run this file again and use another name, for example aambackup."
    exit /b 1
)
if /i "!U!"=="%COMPUTERNAME%" (
    call :fail "The user name must not be the name of this PC." "Use another name, for example aambackup."
    exit /b 1
)
exit /b 0
:baduser
call :fail "The login name is not valid." "Use 1 to 20 characters: letters, digits, dot, dash or underscore. No spaces, because a space in the login name causes quoting trouble in SMB logins."
exit /b 1

:checkshare
>"!CHK!" echo(!S!
findstr /r /c:"^[A-Za-z0-9._-][A-Za-z0-9._-]*[$]*$" "%CHK%" >nul
if errorlevel 1 goto :badshare
for %%r in (ADMIN$ IPC$ PRINT$ FAX$) do if /i "!S!"=="%%r" goto :badshare
findstr /r /c:"^[A-Za-z]\$$" "%CHK%" >nul
if not errorlevel 1 goto :badshare
exit /b 0
:badshare
call :fail "The share name is not valid." "Use letters, digits, dot, dash or underscore. The name must not be a Windows share name such as C$ or ADMIN$."
exit /b 1

:checkfolder
rem Take away trailing backslashes.
:trimf
if "!F!"=="" goto :badfolder
if "!F:~-1!"=="\" (
    set "F=!F:~0,-1!"
    goto :trimf
)
>"!CHK!" echo(!F!
findstr /r /c:"^[A-Za-z]:$" "%CHK%" >nul
if not errorlevel 1 (
    call :fail "The folder is a drive root." "Use a folder on the drive, for example D:\aam_backup. Do not share a whole drive."
    exit /b 1
)
findstr /r /c:"^[A-Za-z]:\\[-A-Za-z0-9 ._()\\]*$" "%CHK%" >nul
if errorlevel 1 goto :badfolder
for %%v in ("%SystemRoot%" "%ProgramFiles%" "%ProgramFiles(x86)%" "%ProgramData%" "%SystemDrive%\Users") do (
    if /i "!F!"=="%%~v" goto :sysfolder
    set "VR=%%~v"
    set "VR=!VR:\=\\!"
    findstr /i /b /r /c:"!VR!\\." "!CHK!" >nul
    if not errorlevel 1 goto :sysfolder
)
exit /b 0
:sysfolder
call :fail "The folder is in or is a system folder." "Use a new folder of its own, for example D:\aam_backup."
exit /b 1
:badfolder
call :fail "The folder path is not valid." "Type a full folder path with a drive letter, for example D:\aam_backup. Use only letters, digits, spaces, dots, dashes, underscores and brackets."
exit /b 1

:checkip
if /i "!IP!"=="LocalSubnet" exit /b 0
>"!CHK!" echo(!IP!
findstr /r /c:"^[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*$" "%CHK%" >nul
if errorlevel 1 (
    call :fail "The IP address is not valid." "Type an IPv4 address such as 192.168.1.10, or LocalSubnet."
    exit /b 1
)
exit /b 0

:useropts
rem Sets password-never-expires and user-cannot-change-password through ADSI (cscript), then checks it.
cscript //nologo "!VBS!" fix "!U!" | "%SystemRoot%\System32\find.exe" "NEVEREXPIRES=YES" >nul
if errorlevel 1 (
    call :fail "The user flag Password Never Expires could not be set." "Set it by hand: Computer Management, Local Users and Groups, Users, the user, tick Password never expires. Then run this file again."
    exit /b 1
)
call :ok "%~1 The password never expires, so the backup does not stop."
exit /b 0

:writevbs
>"!VBS!" echo On Error Resume Next
>>"!VBS!" echo Set a = WScript.Arguments
>>"!VBS!" echo Set u = GetObject("WinNT://./" ^& a(1) ^& ",user")
>>"!VBS!" echo If Err.Number ^<^> 0 Then WScript.Echo "MISSING" : WScript.Quit 3
>>"!VBS!" echo If a(0) = "get" Then WScript.Echo "FULLNAME=" ^& u.FullName : WScript.Quit 0
>>"!VBS!" echo f = u.UserFlags
>>"!VBS!" echo If (f And 65536) = 0 Then f = f + 65536
>>"!VBS!" echo If (f And 64) = 0 Then f = f + 64
>>"!VBS!" echo If (f And 2) ^> 0 Then f = f - 2
>>"!VBS!" echo If (f And 16) ^> 0 Then f = f - 16
>>"!VBS!" echo If (f And 32) ^> 0 Then f = f - 32
>>"!VBS!" echo u.UserFlags = f
>>"!VBS!" echo u.SetInfo
>>"!VBS!" echo If Err.Number ^<^> 0 Then WScript.Echo "ERROR" : WScript.Quit 4
>>"!VBS!" echo If (u.UserFlags And 65536) = 65536 Then WScript.Echo "NEVEREXPIRES=YES"
exit /b 0

rem ---------- network card, Wake-on-LAN, remote shutdown, values ----------
:netinfo
rem Finds the network card of this PC that has the IP address the main server uses (same network as the
rem main server if its IP was given, else the card with the default gateway). Sets NMAC NIP NMASK NBC NDESC NHOW.
if "!SELFTEST!"=="1" if "!AAM_NAS_SELFTEST_NONET!"=="1" set "NETVBS=%TEMP%\aam_nas_does_not_exist.vbs"
if not exist "!NETVBS!" (
    call :note "The file nas_net.vbs is not next to this file, or it does not run. The MAC address and the broadcast address are not found. Copy the whole nas folder to the NAS PC and run this file again."
    goto :netfallback
)
set "SRVARG="
if /i not "!IP!"=="LocalSubnet" set "SRVARG=!IP!"
cscript //nologo "!NETVBS!" pick !SRVARG! > "%TEMP%\aam_nas_pick.txt" 2>nul
for /f "usebackq tokens=1,* delims==" %%a in ("%TEMP%\aam_nas_pick.txt") do (
    if "%%a"=="MAC" set "NMAC=%%b"
    if "%%a"=="IP" set "NIP=%%b"
    if "%%a"=="MASK" set "NMASK=%%b"
    if "%%a"=="BCAST" set "NBC=%%b"
    if "%%a"=="DESC" set "NDESC=%%b"
    if "%%a"=="HOW" set "NHOW=%%b"
)
del "%TEMP%\aam_nas_pick.txt" >nul 2>&1
if "!NMAC!"=="" (
    call :note "No network card with an IPv4 address was found by the helper."
    goto :netfallback
)
set "NHOWTXT=the first card with an address. Check that this is the card the main server reaches."
if "!NHOW!"=="gateway" set "NHOWTXT=the card with the default gateway."
if "!NHOW!"=="subnet" set "NHOWTXT=the card in the same network as the main server."
call :ok "Network card of this PC: !NDESC!. IP !NIP!, mask !NMASK!, MAC !NMAC!, broadcast !NBC!. Chosen because it is !NHOWTXT!"
exit /b 0
:netfallback
echo Find the values by hand. The next lines list every card of this PC. Use the card that has the IP address the main server uses.
getmac /v /fo csv 2>nul
ipconfig /all 2>nul | findstr /i /c:"adapter" /c:"Physical" /c:"IPv4" /c:"Subnet" /c:"Gateway"
echo The broadcast address: write the IP address of the card and change each number to 255 where the mask has 0. For the mask 255.255.255.0, only the last number changes to 255.
exit /b 0

:wolsteps
echo.
echo --- Wake-on-LAN readiness: do these steps on this PC (the NAS) ---
echo The file cannot change the settings of the network card driver or the BIOS. You do it by hand.
if not "!NDESC!"=="" echo The network card to set: !NDESC!   MAC !NMAC!
echo 1. Network card. Press the Windows key and R, type devmgmt.msc, press Enter. Open Network adapters,
echo    double-click the card. On the Power Management tab tick "Allow this device to wake the computer"
echo    and tick "Only allow a magic packet to wake the computer". On the Advanced tab set
echo    "Wake on Magic Packet" to Enabled. If you see "Shutdown Wake-On-Lan", set it to Enabled too.
echo 2. BIOS or UEFI. Restart this PC and open the BIOS setup. Turn on "Wake on LAN" (also named
echo    "Power On By PCI-E" or "Wake on PCI-E"). Turn off "ErP", "EuP" or "Deep Sleep" if you see them:
echo    they cut the power to the network card when the PC is off.
echo 3. Use a network cable, not Wi-Fi, and keep the cable in a switch or router that is on.
echo 4. Fast startup (Windows 8 and later) stops the wake from a full shutdown. It must be off.
call :readhb
if "!HB!"=="" (
    call :note "This Windows version has no Fast startup. Nothing to turn off."
) else if "!HB!"=="0x0" (
    call :ok "Fast startup is already off."
) else (
    set "DOFAST=N"
    if "!SELFTEST!"=="1" (
        if /i "!AAM_NAS_SELFTEST_FAST!"=="Y" set "DOFAST=Y"
    ) else (
        call :askyn "Fast startup is on. Turn it off now? The file sets the registry value HiberbootEnabled to 0. Hibernate stays as it is." Y
        if not errorlevel 1 set "DOFAST=Y"
    )
    if "!DOFAST!"=="Y" (
        reg add "HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Power" /v HiberbootEnabled /t REG_DWORD /d 0 /f >nul 2>&1
        call :readhb
        if "!HB!"=="0x0" (call :ok "Fast startup is off now.") else call :fail "Fast startup could not be turned off." "Do it by hand: Control Panel, Power Options, Choose what the power buttons do, Change settings that are currently unavailable, clear Turn on fast startup. Or run powercfg /h off in a command window as administrator. A group policy can also force it on."
    ) else (
        call :note "Fast startup stays on. To turn it off by hand: Control Panel, Power Options, Choose what the power buttons do, Change settings that are currently unavailable, clear Turn on fast startup. Or run powercfg /h off as administrator."
    )
)
if not "!NDESC!"=="" (
    powercfg /devicequery wake_armed > "%TEMP%\aam_nas_wake.txt" 2>nul
    if not errorlevel 1 (
        "%SystemRoot%\System32\find.exe" /i "!NDESC!" "%TEMP%\aam_nas_wake.txt" >nul
        if errorlevel 1 (call :note "Windows does not list this card as allowed to wake the PC. Do step 1.") else call :ok "Windows lists this card as allowed to wake the PC."
    )
    del "%TEMP%\aam_nas_wake.txt" >nul 2>&1
)
echo 5. Test: turn this PC off fully. On the main server, in AAM Backup Setup, press Test Wake-Up.
exit /b 0

:readhb
set "HB="
for /f "tokens=3" %%a in ('reg query "HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Power" /v HiberbootEnabled 2^>nul ^| "%SystemRoot%\System32\find.exe" "HiberbootEnabled"') do set "HB=%%a"
exit /b 0

:shutsteps
echo.
echo --- Remote shutdown readiness ---
echo AAM Backup runs shutdown.exe /m \\%COMPUTERNAME% /s /t 60 /f on the main server. It uses the NAS User
echo and the password you type in AAM Backup Setup. This PC accepts it only if that user has the user
echo right "Force shutdown from a remote system". This file gives that one right to !UFULL!. It
echo gives no other right and does not make the user an administrator.
set "USID="
cscript //nologo "!NETVBS!" sid "!U!" > "%TEMP%\aam_nas_sid.txt" 2>nul
for /f "usebackq tokens=1,* delims==" %%a in ("%TEMP%\aam_nas_sid.txt") do if "%%a"=="SID" set "USID=%%b"
del "%TEMP%\aam_nas_sid.txt" >nul 2>&1
if "!USID!"=="" (
    call :fail "The SID of the user !U! was not found." "Check that the user exists and that nas_net.vbs is next to this file. Then run this file again."
    exit /b 0
)
set "ISADM=NO"
cscript //nologo "!NETVBS!" ingroup "!U!" 2>nul | "%SystemRoot%\System32\find.exe" "ADMIN=YES" >nul
if not errorlevel 1 set "ISADM=YES"
if "!ISADM!"=="YES" (
    call :note "The user !U! is a member of Administrators on this PC. This file did not do that. An administrator can be used for remote shutdown, but a normal user is safer: remove the user from Administrators if you can."
) else (
    call :ok "The user !U! is not an administrator."
)
set "SECEXP=%TEMP%\aam_nas_sec_exp.inf"
set "SECINF=%TEMP%\aam_nas_sec_set.inf"
set "SECDB=%TEMP%\aam_nas_sec.sdb"
set "SECTXT=%TEMP%\aam_nas_sec.txt"
secedit /export /cfg "!SECEXP!" /areas USER_RIGHTS >nul 2>&1
if errorlevel 1 (
    call :fail "The user rights of this PC could not be read (secedit /export)." "Run this file as administrator. If it fails again, give the right by hand: Local Security Policy, Local Policies, User Rights Assignment, Force shutdown from a remote system, add !UFULL!."
    goto :shutclean
)
cscript //nologo "!NETVBS!" privinf "!SECEXP!" "!SECINF!" !USID! "!U!" > "!SECTXT!" 2>nul
"%SystemRoot%\System32\find.exe" "HAD=YES" "!SECTXT!" >nul
if not errorlevel 1 (
    call :ok "!UFULL! already has the right Force shutdown from a remote system."
    set "SHUTOK=1"
    goto :shutfw
)
"%SystemRoot%\System32\find.exe" "HAD=NO" "!SECTXT!" >nul
if errorlevel 1 (
    call :fail "The user right list could not be built." "Give the right by hand: Local Security Policy, Local Policies, User Rights Assignment, Force shutdown from a remote system, add !UFULL!."
    goto :shutclean
)
secedit /configure /db "!SECDB!" /cfg "!SECINF!" /areas USER_RIGHTS /quiet >nul 2>&1
secedit /export /cfg "!SECEXP!" /areas USER_RIGHTS >nul 2>&1
cscript //nologo "!NETVBS!" privinf "!SECEXP!" "!SECINF!" !USID! "!U!" > "!SECTXT!" 2>nul
"%SystemRoot%\System32\find.exe" "HAD=YES" "!SECTXT!" >nul
if errorlevel 1 (
    call :fail "The right Force shutdown from a remote system was not set." "Give the right by hand: Local Security Policy, Local Policies, User Rights Assignment, Force shutdown from a remote system, add !UFULL!. On a PC in a domain, a group policy can override a local setting: ask the domain administrator."
    goto :shutclean
)
call :ok "!UFULL! has the right Force shutdown from a remote system now. Only this one right was changed."
set "SHUTOK=1"
:shutfw
rem The shutdown call is an RPC call to the program wininit.exe. Windows has the rule group Remote Shutdown for it:
rem the RPC endpoint mapper (TCP 135) and the RPC ports. Same narrow scope as the SMB rule: Private and Domain only.
set "RULE2=AAM Backup NAS Shutdown RPC-EP-In"
set "RULE3=AAM Backup NAS Shutdown RPC-In"
netsh advfirewall firewall delete rule name="!RULE2!" >nul 2>&1
netsh advfirewall firewall delete rule name="!RULE3!" >nul 2>&1
netsh advfirewall firewall add rule name="!RULE2!" dir=in action=allow protocol=TCP localport=RPC-EPMap program="%SystemRoot%\System32\wininit.exe" profile=private,domain remoteip=!IP! enable=yes >nul 2>&1
set "FW2=!errorlevel!"
netsh advfirewall firewall add rule name="!RULE3!" dir=in action=allow protocol=TCP localport=RPC program="%SystemRoot%\System32\wininit.exe" profile=private,domain remoteip=!IP! enable=yes >nul 2>&1
set "FW3=!errorlevel!"
if not "!FW2!!FW3!"=="00" (
    netsh advfirewall firewall delete rule name="!RULE2!" >nul 2>&1
    netsh advfirewall firewall delete rule name="!RULE3!" >nul 2>&1
    call :fail "The firewall rules for remote shutdown could not be made." "Open Windows Firewall with Advanced Security, Inbound Rules, and turn on the two rules of the group Remote Shutdown. Set their scope to the main server IP address and their profile to Private and Domain only."
    goto :shutclean
)
set "FWBAD=0"
for %%r in ("!RULE2!" "!RULE3!") do (
    netsh advfirewall firewall show rule name=%%r verbose > "%TEMP%\aam_nas_fw2.txt" 2>&1
    "%SystemRoot%\System32\find.exe" /i "Public" "%TEMP%\aam_nas_fw2.txt" >nul
    if not errorlevel 1 set "FWBAD=1"
    "%SystemRoot%\System32\find.exe" /i "Private" "%TEMP%\aam_nas_fw2.txt" >nul
    if errorlevel 1 set "FWBAD=1"
)
del "%TEMP%\aam_nas_fw2.txt" >nul 2>&1
if "!FWBAD!"=="1" (
    call :fail "The firewall rules for remote shutdown are not as planned." "Delete the rules !RULE2! and !RULE3! by hand and run this file again."
) else (
    set "SHUTFW=1"
    call :ok "Firewall rules for remote shutdown: wininit.exe, RPC endpoint mapper and RPC ports, for !IP!, on Private and Domain networks only (not Public)."
)
call :note "The remote UAC filter (LocalAccountTokenFilterPolicy) changes only the token of administrator accounts. This user is a normal user, so the filter does not touch this right. Not tested on every Windows version."
call :note "On a PC in a domain, a group policy that sets Force shutdown from a remote system replaces this local setting. If the shutdown test fails with Access denied, ask the domain administrator to give !UFULL! that right in the policy."
:shutclean
del "!SECEXP!" "!SECINF!" "!SECDB!" "!SECTXT!" >nul 2>&1
exit /b 0

:setvalues
rem The values file goes in the folder of the file that was double-clicked (the NAS folder of the kit).
rem If that folder is read-only (a write-protected pen drive), it goes on the Desktop, then in TEMP.
rem Test mode: the folder of the log, so tests do not write into the kit.
set "VDIR=!TOPDIR!"
if "!SELFTEST!"=="1" for %%l in ("!LOG!") do set "VDIR=%%~dpl"
set "VFALL=0"
(>"!VDIR!aam_nas_w.tmp" echo x) 2>nul || set "VFALL=1"
if "!VFALL!"=="1" (
    set "VDIR=%USERPROFILE%\Desktop\"
    (>"!VDIR!aam_nas_w.tmp" echo x) 2>nul || set "VDIR=%TEMP%\"
)
del "!VDIR!aam_nas_w.tmp" >nul 2>&1
set "VALUES=!VDIR!AAM NAS values.txt"
exit /b 0

:out
rem Prints one line and appends it to the values file. Never used for a password.
set "_L=%~1"
echo(!_L!
>>"!VALUES!" echo(!_L!
exit /b 0

:say
rem Prints one line on the screen only.
set "_L=%~1"
echo(!_L!
exit /b 0

:values
set "YNW=No"
if "!WANTWOL!"=="Y" set "YNW=Yes"
set "YNS=No"
if "!WANTSHUT!"=="Y" set "YNS=Yes"
call :say ""
call :say "=== Type these in the AAM Backup installer ==="
call :say "(The installer can read the same lines from the file AAM NAS values.txt.)"
set "_L=AAM NAS values (made %DATE% %TIME% on %COMPUTERNAME%)"
echo(!_L!
>"!VALUES!" echo(!_L!
if errorlevel 1 (
    call :fail "The values file could not be written: !VALUES!" "Copy the values from this window by hand."
    exit /b 0
)
call :out "NAS Path: \\%COMPUTERNAME%\!S!"
call :out "NAS User: !UFULL!"
call :out "NAS Password: (type the password you chose. It is not saved here.)"
call :out "NAS Turns On By Itself: !YNW!"
if not "!NMAC!"=="" call :out "NAS MAC Address: !NMAC!"
if not "!NBC!"=="" call :out "NAS Broadcast Address: !NBC!"
if not "!NIP!"=="" call :out "NAS IP Address: !NIP!"
call :out "NAS Shuts Down After Backup: !YNS!"
call :say ""
if "!NMAC!"=="" call :say "The MAC address and the broadcast address are not in the list: the network card was not found. Read them in the list above (Physical Address of the card) and type them by hand."
call :say "In the installer, page NAS (Optional): NAS Path, NAS User, NAS Password."
if "!WANTSHUT!"=="Y" (
    call :say "  Tick the box 'Shut The NAS Down After Its Backup' (you answered Y)."
) else (
    call :say "  Leave the box 'Shut The NAS Down After Its Backup' clear (you answered N)."
)
if "!WANTWOL!"=="Y" (
    call :say "In the installer, page NAS Wake-Up (Optional): type NAS MAC Address and NAS Broadcast Address (you answered Y). Do the card and BIOS steps above first."
) else (
    call :say "In the installer, page NAS Wake-Up (Optional): leave both empty (you answered N). Type them only if you set up Wake-on-LAN later."
)
if "!WANTSHUT!"=="Y" (
    call :say "  The box 'Shut Down The NAS Now To Do This Test': tick it only to test the shutdown. The NAS turns off. It works only if 'Shut The NAS Down After Its Backup' is ticked."
) else (
    call :say "  The box 'Shut Down The NAS Now To Do This Test': do not tick it."
)
if not "!NIP!"=="" call :say "AAM Backup has no field for the NAS IP. If the main server cannot find this PC by its name, type the IP in NAS Path instead of the name: \\!NIP!\!S!"
call :say "Then press Test NAS, and Test Wake-Up or Test Shutdown if you use them."
if "!VDIR!"=="!TOPDIR!" (
    call :say "The values file is saved here: !VALUES!"
) else if not "!SELFTEST!"=="1" (
    call :say "The folder of this file is read-only. The values file went to: !VALUES!"
    call :say "Copy it back to the NAS folder of the kit."
)
call :say "Bring AAM NAS values.txt back to the kit folder on the main server, in the NAS folder."
call :say "Drag it with the mouse. Do not use Copy and Paste: AAM Cloud Setup may have the app password on the clipboard."
exit /b 0
