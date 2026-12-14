#!/bin/sh
# Usage: remote.sh script.ps1 [args...]  -- copy a script to the trial box and run it there (PowerShell 5.1).
S="$1"; shift
scp -q "$S" innoviztawinserver2016:C:/v2trial_stage/fi_$(basename "$S") || exit 1
ssh innoviztawinserver2016 "powershell -NoProfile -ExecutionPolicy Bypass -File C:\\v2trial_stage\\fi_$(basename "$S") $*" 2>&1 | grep -v '^\*\*'
