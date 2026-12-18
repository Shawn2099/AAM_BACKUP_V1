@echo off
rem 0 - CHECK THIS KIT.cmd: made by tools\support_kit\build_kit.ps1 from CHECK_THIS_KIT.template.cmd. Do not edit the copy in a kit.
rem Checks the AAM Support Kit before a client visit: files present, SHA256 against SHA256SUMS.txt (certutil), the gcloud
rem zip (AAMCloudSetup.exe -check: the zip against the pin built into the program; no unpack), no files of a client
rem left in the kit, the "downloaded from the internet" mark, the kit path and the free disk space. No PowerShell, no
rem network, no sign-in. Windows 7 / Server 2008 and newer (the gcloud check needs Windows 10 / Server 2016 or newer).
rem Ends with KIT IS READY (exit 0) or a numbered list of fixes (exit 1). Option /nopause (tests): no pause at the end.
setlocal DisableDelayedExpansion
title Check the AAM Support Kit
set "AUTO=0"
if /i "%~1"=="/nopause" set "AUTO=1"
set "KIT=%~dp0"
echo AAM Support Kit {{VERSION}}: check of this kit folder
rem A path is never echoed with %...% (a kit folder with & in its name would run the rest as a command).
for %%k in ("%KIT%") do echo   %%~k
for /f "tokens=*" %%v in ('ver') do echo   %%v
echo.

rem ---- a ! in the path breaks batch files (and the NAS files): stop here, before delayed expansion
if "%KIT:!=%"=="%KIT%" goto :nobang
echo [FAILED] The path of the kit folder has a ! in it.
echo.
echo ======== NOT READY: do this fix, then run this check again ========
echo 1. Move or rename the kit folder so that its path has no ! in it.
if "%AUTO%"=="0" pause
exit /b 1
:nobang
set "ONNET=0"
if "%KIT:~0,2%"=="\\" set "ONNET=1"
if "%ONNET%"=="0" net use "%~d0" >nul 2>&1
if "%ONNET%"=="0" if not errorlevel 1 set "ONNET=1"

rem From here on the kit path is only used as !KIT! and never passed through call. %KIT% on a line with a ! loses
rem every ^ of the path (delayed expansion), and call doubles ^ and expands % again. A kit folder named "a^b" or
rem "50% off" must work (test: check_kit_test.ps1).
rem One case no .cmd file can handle: a folder name with a word between two % signs, such as %TEMP%. Windows itself
rem changes the path before this file starts, so no file of the kit starts there (SITE_PROBLEM_CARD: kit folder name with two % signs).
setlocal EnableDelayedExpansion
set /a NF=0, MISS=0, BAD=0, NSUM=0, CERTBAD=0, LEFT=0, EXTRA=0
set "CSBAD=0"

rem ---- 1. the kit folder
if "!ONNET!"=="1" (
    echo [FAILED] The kit runs from a network share or a mapped network drive.
    call :addfix "Copy the whole kit folder to this PC's own disk or to a pen drive, and run it from there. The NAS files and CLEAN UP.cmd refuse a network folder too."
) else echo [OK] The kit is on a local disk or a pen drive.
rem The longest kit file is about 70 characters (the gcloud zip); a path is at most 260 characters on Windows.
if not "!KIT:~150,1!"=="" (
    echo [FAILED] The path of the kit folder is longer than 150 characters.
    call :addfix "Move the kit folder to a short path, for example C:\AAMKit or the top of the pen drive. Then run this check again."
)
if exist "!KIT!TEST KIT - NOT FOR A CLIENT.txt" (
    echo [FAILED] This is a TEST KIT: its gcloud zip is a fake for tests.
    call :addfix "Never take a test kit to a client. Build the kit again at the office without -TestGcloudDir (OWNER_REHEARSAL, step 1)."
)

rem ---- 2. every file of the kit is there
if not exist "!KIT!SHA256SUMS.txt" if not exist "!KIT!START HERE.html" (
    echo [FAILED] This file is not in a kit folder.
    echo.
    echo ======== NOT READY: do this fix, then run this check again ========
    echo 1. If you opened the zip and double-clicked this file inside it: close it. Right-click the zip, Properties, tick Unblock, OK. Then right-click the zip, Extract All, and run 0 - CHECK THIS KIT.cmd in the extracted folder.
    if "!AUTO!"=="0" pause
    exit /b 1
)
{{NEED}}
if !MISS!==0 (echo [OK] All {{NFILES}} files of the kit are there.) else echo [FAILED] !MISS! file^(s^) of the kit are missing ^(listed above^).
rem the gcloud folder holds only the pinned zip: anything else in it is not from the build
set "GN=0"
if exist "!KIT!gcloud\" for /f %%n in ('dir /s /b /a-d "!KIT!gcloud" 2^>nul ^| find /c /v ""') do set "GN=%%n"
if not "!GN!"=="1" if exist "!KIT!gcloud\" (
    echo [EXTRA] The gcloud folder has !GN! files, the kit was built with 1 ^(the gcloud zip^).
    set /a EXTRA+=1
)

rem ---- 3. SHA256 of each file against SHA256SUMS.txt
set "SETUPOK=1"
if exist "!KIT!SHA256SUMS.txt" (
    for /f "usebackq tokens=1,* delims= " %%a in ("!KIT!SHA256SUMS.txt") do call :hashone "%%a" "%%b"
    if not !NSUM!=={{NSUMS}} (
        echo [CHANGED] SHA256SUMS.txt has !NSUM! lines, the kit was built with {{NSUMS}}.
        set /a BAD+=1
    )
    if !CERTBAD! gtr 0 (
        echo [FAILED] certutil could not make SHA256 for !CERTBAD! file^(s^) on this Windows.
        call :addfix "The files could not be checked on this PC (certutil gives no SHA256 here). Run this check on Windows 10 or 11, or Windows Server 2016 or newer."
    ) else if !BAD!==0 echo [OK] Every file matches SHA256SUMS.txt ^(!NSUM! files^).
)
if not !MISS!==0 set "SETUPOK=0"
if not !BAD!==0 set "SETUPOK=0"
if "!SETUPOK!"=="0" call :addfix "Files of the kit are missing or changed (listed above). Delete this kit folder. Extract the kit again from the original zip, or copy it again from the office. Then run this check again."

rem ---- 4. Cloud Setup and the gcloud zip: AAMCloudSetup.exe -check (no network, no sign-in, no unpack)
set "WMAJ="
for /f "tokens=2 delims=[]" %%v in ('ver') do for /f "tokens=2 delims=. " %%m in ("%%v") do set "WMAJ=%%m"
if not exist "!KIT!AAMCloudSetup.exe" (
    echo [FAILED] Cloud Setup check: not done, AAMCloudSetup.exe is missing.
) else if "!CSBAD!"=="1" (
    echo [FAILED] Cloud Setup check: not done, AAMCloudSetup.exe is changed, so it is not started.
) else call :cscheck

rem ---- 5. no files of a client in the kit
rem Full paths only: a wildcard in a plain for list is matched against the CURRENT folder, not the kit.
for %%r in ("" "NAS\") do for %%g in ("!KIT!%%~rAAM NAS values.txt" "!KIT!%%~rAAM Cloud values.txt" "!KIT!%%~rNAS Prepare.log" "!KIT!%%~r*-aam-key*.json" "!KIT!%%~r*-aam-setup-summary.txt" "!KIT!%%~rAAM Cloud people.txt" "!KIT!%%~rAAM Cloud Setup.log") do if exist "%%~g" call :leftover "%%~r%%~nxg"
for %%r in ("" "NAS\") do for %%g in ("!KIT!%%~r*.json" "!KIT!%%~r*.log" "!KIT!%%~r*values.txt" "!KIT!%%~r*summary.txt") do if exist "%%~g" call :extra "%%~r%%~nxg"
if !LEFT!==0 if !EXTRA!==0 echo [OK] No files of a client are in the kit.
if not !LEFT!==0 call :addfix "Files of a client are in the kit (LEFTOVER above). If they are from an EARLIER client: run CLEAN UP.cmd, answer Y, then run this check again. (Run this check before Cloud Setup: during a visit these files are expected.)"
if not !EXTRA!==0 call :addfix "Files that are not part of the kit are in it (EXTRA above). Delete them by hand, then run this check again."

rem ---- 6. the mark "downloaded from the internet" (Mark of the Web: the zip was not unblocked)
set "MOTW=0"
for %%f in ("AAMCloudSetup.exe" "{{SETUP}}" "1 - Run AAM Cloud Setup.cmd" "3 - Install AAM Backup.cmd" "CLEAN UP.cmd" "START HERE.html" "NAS\nas_common.cmd") do call :motw "%%~f"
if "!MOTW!"=="0" (echo [OK] The files are not marked as downloaded from the internet.) else (
    echo [FAILED] Windows marks the kit files as downloaded from the internet: the zip was not unblocked.
    call :addfix "Delete this kit folder. Right-click the zip file, Properties, tick Unblock at the bottom, OK. Extract the zip again (right-click, Extract All). Then run this check again."
)

rem ---- 7. free disk space (the kit drive; the system drive, where the installer runs)
rem the system drive: the installer (500 MB at least) and the Google tools that AAM Cloud Setup unpacks there (about 1 GB)
call :space KIT "the kit drive" 200 "Make at least 200 MB free on the drive of the kit folder (AAM Cloud Setup writes its files there)."
set "SYSD=%SystemDrive%\"
call :space SYSD "drive %SystemDrive%" 2000 "Make at least 2 GB free on drive %SystemDrive%: the installer stops below 500 MB and AAM Cloud Setup needs about 1 GB there for the Google tools. This matters on the main server."

rem ---- the result
echo.
if !NF!==0 (
    echo ================================
    echo         KIT IS READY
    echo ================================
    if "!AUTO!"=="0" pause
    exit /b 0
)
echo ======== NOT READY: do these fixes, then run this check again ========
for /l %%i in (1,1,!NF!) do echo %%i. !FIX%%i!
echo.
echo The card "If something goes wrong on site" is in Docs\SITE_PROBLEM_CARD.html.
if "!AUTO!"=="0" pause
exit /b 1

rem ---------- subroutines ----------
:addfix
set /a NF+=1
set "FIX!NF!=%~1"
exit /b 0

:need
if exist "!KIT!%~1" exit /b 0
echo [MISSING] %~1
set /a MISS+=1
exit /b 0

:hashone
set /a NSUM+=1
set "WANT=%~1"
set "REL=%~2"
if "!REL:~0,1!"=="*" set "REL=!REL:~1!"
set "REL=!REL:/=\!"
rem A line for a file that is not there is never skipped: a changed name in SHA256SUMS.txt would leave a file unchecked.
if not exist "!KIT!!REL!" (
    echo [CHANGED] SHA256SUMS.txt names !REL!, which is not in the kit folder.
    set /a BAD+=1
    exit /b 0
)
set "GOT="
for /f "skip=1 delims=" %%h in ('certutil -hashfile "!KIT!!REL!" SHA256 2^>nul') do if not defined GOT set "GOT=%%h"
if defined GOT set "GOT=!GOT: =!"
set "HEX=0"
if defined GOT echo(!GOT!| findstr /r /i "^[0-9a-f][0-9a-f]*$" >nul && set "HEX=1"
if "!HEX!"=="1" if "!GOT:~63,1!"=="" set "HEX=0"
if "!HEX!"=="1" if not "!GOT:~64,1!"=="" set "HEX=0"
if "!HEX!"=="0" (
    set /a CERTBAD+=1
    exit /b 0
)
if /i "!GOT!"=="!WANT!" exit /b 0
echo [CHANGED] !REL!  ^(its SHA256 is not the one in SHA256SUMS.txt^)
set /a BAD+=1
if /i "!REL!"=="AAMCloudSetup.exe" set "CSBAD=1"
exit /b 0

:cscheck
rem Go programs need Windows 10 or Server 2016 or newer (version 10.0).
if "!WMAJ!"=="" goto :cscheck_run
if "!WMAJ:~1!"=="" (
    echo [NOTE] Cloud Setup check: not done. AAMCloudSetup.exe needs Windows 10 or Server 2016 or newer.
    call :addfix "Run this check again on the main server or on a Windows 10 or 11 PC, to check AAMCloudSetup.exe and the gcloud zip."
    exit /b 0
)
:cscheck_run
echo Checking the gcloud zip ^(a few seconds^) ...
set "CSOK=0"
for /f "delims=" %%s in ('""!KIT!AAMCloudSetup.exe" -check 2^>^&1"') do (
    echo   %%s
    if "%%s"=="Cloud Setup check: OK" set "CSOK=1"
)
if "!CSOK!"=="1" (
    echo [OK] Cloud Setup check: the gcloud zip is Google's gcloud {{GVERSION}}, unchanged. AAM Cloud Setup unpacks it the first time ^(about 1-3 minutes^).
    exit /b 0
)
echo [FAILED] Cloud Setup check ^(the lines above^).
call :addfix "AAMCloudSetup.exe or the gcloud zip is missing or changed (the lines above say what). Delete this kit folder. Extract the kit again from the original zip, or copy it again from the office. Then run this check again."
exit /b 0

:leftover
set "P=!KIT!%~1"
echo [LEFTOVER] !P!
set /a LEFT+=1
exit /b 0

:extra
rem the files of a client that CLEAN UP.cmd deletes are counted as LEFTOVER already
echo(%~nx1| findstr /i /r /c:"-aam-key.*\.json$" /c:"-aam-setup-summary\.txt$" /c:"^AAM NAS values\.txt$" /c:"^AAM Cloud values\.txt$" /c:"^NAS Prepare\.log$" /c:"^AAM Cloud people\.txt$" /c:"^AAM Cloud Setup\.log$" >nul
if not errorlevel 1 exit /b 0
set "P=!KIT!%~1"
echo [EXTRA] !P!
set /a EXTRA+=1
exit /b 0

:motw
if not exist "!KIT!%~1" exit /b 0
rem A failed input redirection does not set ERRORLEVEL, but it does run the part after ||.
set "HAS=1"
(more < "!KIT!%~1:Zone.Identifier") >nul 2>&1 || set "HAS=0"
if "!HAS!"=="0" exit /b 0
echo [MARKED] %~1
set "MOTW=1"
exit /b 0

:space
rem %1 = the NAME of the variable that holds the folder (a path is never passed through call: it doubles ^ and expands %), %2 = name, %3 = MB needed, %4 = fix. dir prints the free bytes in its last line (3rd word).
set "FREE="
for /f "tokens=3" %%f in ('dir /-c "!%~1!" 2^>nul') do set "FREE=%%f"
set "NUM=0"
if defined FREE echo(!FREE!| findstr /r "^[0-9][0-9]*$" >nul && set "NUM=1"
if "!NUM!"=="0" (
    echo [NOTE] The free space on %~2 could not be read.
    exit /b 0
)
set "MB=0"
if not "!FREE:~6!"=="" set "MB=!FREE:~0,-6!"
if "!MB:~9!"=="" (set /a GB=MB/1000) else set "GB=many"
if "!MB:~9!"=="" if !MB! lss %~3 (
    echo [FAILED] Only about !MB! MB free on %~2.
    call :addfix "%~4"
    exit /b 0
)
echo [OK] About !GB! GB free on %~2.
exit /b 0
