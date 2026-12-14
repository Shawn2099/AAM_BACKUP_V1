#!/bin/sh
# Usage: run_remote.sh <script.ps1> [args...]
# Stage the runbook (flat) on the trial box in C:\v2trial_stage\dc and run one step there, elevated Administrator
# over ssh (Windows PowerShell 5.1). Needs: ssh alias innoviztawinserver2016. Run from the repo root.
# Example (dry run first, always): sh tools/trial/dc_promotion/run_remote.sh 01_precheck.ps1
# NOT executed by the author of this file: it copies files to the box.
S="$1"; shift
H=innoviztawinserver2016
D=tools/trial
ssh "$H" 'powershell -NoProfile -Command "New-Item -ItemType Directory -Force C:\v2trial_stage\dc | Out-Null"' 2>&1 | grep -v '^\*\*'
for f in $D/dc_promotion/*.ps1 $D/upgrade_common.ps1 $D/upgrade_db_query.py $D/doctor_as_system.ps1 $D/final_tests/ft_lib.ps1; do
  scp -q "$f" "$H:C:/v2trial_stage/dc/$(basename "$f")" || exit 1
done
ssh "$H" "powershell -NoProfile -ExecutionPolicy Bypass -File C:\\v2trial_stage\\dc\\$S $*" 2>&1 | grep -v '^\*\*'
