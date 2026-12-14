#!/bin/sh
# Copy the fresh_install tools to the trial box (C:\v2trial_stage\fresh_install).
cd "$(dirname "$0")" || exit 1
ssh innoviztawinserver2016 'powershell -NoProfile -Command "New-Item -ItemType Directory -Force C:\v2trial_stage\fresh_install | Out-Null"' 2>&1 | grep -v '^\*\*'
scp -q *.ps1 innoviztawinserver2016:C:/v2trial_stage/fresh_install/
