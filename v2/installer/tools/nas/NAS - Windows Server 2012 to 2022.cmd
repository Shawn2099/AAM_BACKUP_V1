@echo off
rem Prepare this PC as the NAS for AAM Backup: for Windows Server 2012, 2012 R2, 2016, 2019 and 2022.
rem Right-click this file and choose "Run as administrator". If this is the wrong file for your
rem Windows, it stops before it changes anything and tells you which file to run.
setlocal
set "AAMP=%~dp0"
if "%AAMP:~0,2%"=="\\" (
    echo This file runs from a network share. Copy the NAS folder to this PC's disk or a pen drive, then run it from there.
    if /i not "%~1"=="/preview" if /i not "%~1"=="/selftest" pause
    exit /b 3
)
set "FAMILY=SRV12"
set "TOPFILE=%~f0"
if not exist "%~dp0nas_common.cmd" (
    echo The file nas_common.cmd is missing next to this file. Copy the whole nas folder to the NAS PC.
    pause
    exit /b 1
)
rem The kit path is never passed through call: call doubles a caret and expands a percent sign again (P312).
cd /d "%~dp0"
call .\nas_common.cmd %*
exit /b %errorlevel%
