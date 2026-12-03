#!/bin/bash
# Runs a local PowerShell script on the trial box over ssh as -EncodedCommand (base64 UTF-16LE), so no
# quoting survives the ssh hop. Usage (Git Bash on the dev PC):  tools/harness/box_ps.sh script.ps1 [host]
# Host defaults to innoviztawinserver2016 (ssh config alias). Progress records and CLIXML noise are dropped.
host=${2:-innoviztawinserver2016}
tmp=$(mktemp); { echo '$ProgressPreference="SilentlyContinue"'; cat "$1"; } > "$tmp"
enc=$(iconv -f UTF-8 -t UTF-16LE "$tmp" | base64 -w0); rm -f "$tmp"
ssh -o BatchMode=yes -o ConnectTimeout=20 -o LogLevel=ERROR "$host" "powershell -NoProfile -NonInteractive -EncodedCommand $enc" 2>&1 \
  | grep -v -e 'post-quantum' -e 'store now' -e 'openssh.com/pq' -e 'may need to be upgraded' -e '^#< CLIXML' -e '^<Objs'
