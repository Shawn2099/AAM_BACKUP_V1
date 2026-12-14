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
rem Then it shows what to type on the NAS page of AAM Backup Setup.
rem You can run it again at any time. It does not make anything twice.
rem
rem Test mode (our own tests only):
rem   "NAS - ....cmd" /selftest user share folder serverip logfile
rem It asks no questions and does not elevate. For a new user it reads the password from the
rem environment variable AAM_NAS_SELFTEST_PW. Normal mode has no password parameter.
rem =======================================================================
setlocal EnableExtensions EnableDelayedExpansion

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
set "EV=%TEMP%\aam_nas_elevate.vbs"

if /i "%~1"=="/selftest" (
    set "SELFTEST=1"
    set "U=%~2"
    set "S=%~3"
    set "F=%~4"
    set "IP=%~5"
    if not "%~6"=="" set "LOG=%~6"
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
call :ok "Folder !F!: !UFULL! has Modify. Administrators and SYSTEM have Full control. No other account has rights."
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

rem ---------- 7. Result ----------
:result
echo.
if not "!FAILS!"=="0" (
    echo Not finished: !FAILS! step^(s^) failed. Read the fix lines above. Then run this file again. It is safe to run it again.
    goto :end
)
echo Done. Type this in AAM Backup Setup, on the NAS page:
echo   NAS Path:      \\%COMPUTERNAME%\!S!
echo   NAS User:      !UFULL!
echo   NAS Password:  the password you typed
echo Then press Test NAS.
>>"!LOG!" echo NAS Path \\%COMPUTERNAME%\!S!  NAS User !UFULL!  NAS Password: not logged.
goto :end

:end
del "!VBS!" >nul 2>&1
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
echo(!U!| findstr /r /c:"^[A-Za-z0-9._-][A-Za-z0-9._-]*$" >nul
if errorlevel 1 goto :baduser
if not "!U:~20,1!"=="" goto :baduser
echo(!U!| findstr /r /c:"^\.*$" >nul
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
echo(!S!| findstr /r /c:"^[A-Za-z0-9._-][A-Za-z0-9._-]*[$]*$" >nul
if errorlevel 1 goto :badshare
for %%r in (ADMIN$ IPC$ PRINT$ FAX$) do if /i "!S!"=="%%r" goto :badshare
echo(!S!| findstr /r /c:"^[A-Za-z]\$$" >nul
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
echo(!F!| findstr /r /c:"^[A-Za-z]:$" >nul
if not errorlevel 1 (
    call :fail "The folder is a drive root." "Use a folder on the drive, for example D:\aam_backup. Do not share a whole drive."
    exit /b 1
)
echo(!F!| findstr /r /c:"^[A-Za-z]:\\[-A-Za-z0-9 ._()\\]*$" >nul
if errorlevel 1 goto :badfolder
for %%v in ("%SystemRoot%" "%ProgramFiles%" "%ProgramFiles(x86)%" "%ProgramData%" "%SystemDrive%\Users") do (
    if /i "!F!"=="%%~v" goto :sysfolder
    set "VR=%%~v"
    set "VR=!VR:\=\\!"
    echo(!F!| findstr /i /b /r /c:"!VR!\\." >nul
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
echo(!IP!| findstr /r /c:"^[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*$" >nul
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
