@echo off
rem Prepare this PC as the NAS for AAM Backup: for Windows 7, 8 and 8.1 (not a server).
rem Right-click this file and choose "Run as administrator". If this is the wrong file for your
rem Windows, it stops before it changes anything and tells you which file to run.
setlocal
set "FAMILY=CLI78"
set "TOPFILE=%~f0"
if not exist "%~dp0nas_common.cmd" (
    echo The file nas_common.cmd is missing next to this file. Copy the whole nas folder to the NAS PC.
    pause
    exit /b 1
)
call "%~dp0nas_common.cmd" %*
exit /b %errorlevel%
