# recreate_dev_nas_share.ps1 - recreate the 14-night trial's NAS share on the development PC.
# Run ELEVATED on the dev PC (DESKTOP-N7II2M6). Re-runnable: it changes only what is missing.
# Layout as surveyed on 2026-12-03 (docs/experiments/2026-12-03_existing_install_survey.md):
#   share aam_nas = C:\AAM_NAS, share permission DESKTOP-N7II2M6\aambackup Change,
#   NTFS aambackup Modify; the trial box writes to \\DESKTOP-N7II2M6\aam_nas\v2trial.
# The folder is left EMPTY (no .AAM_TARGET_MOUNTED marker): the next NAS backup blocks with AAM-DST-09
# until the admin approves the new place in the dashboard (or `aam decide adopt_target`). That is intended.
#Requires -RunAsAdministrator
param([string]$Root = 'C:\AAM_NAS', [string]$Share = 'aam_nas', [string]$Account = "$env:COMPUTERNAME\aambackup")
$ErrorActionPreference = 'Stop'

$null = & net.exe user ($Account.Split('\')[-1]) 2>&1
if ($LASTEXITCODE -ne 0) { throw "Account $Account does not exist. Create it first (see the 2026-12-03 survey)." }

New-Item -ItemType Directory -Force -Path (Join-Path $Root 'v2trial') | Out-Null
$acl = Get-Acl $Root
$rule = New-Object System.Security.AccessControl.FileSystemAccessRule($Account, 'Modify', 'ContainerInherit,ObjectInherit', 'None', 'Allow')
$acl.AddAccessRule($rule); Set-Acl -Path $Root -AclObject $acl

$s = Get-SmbShare -Name $Share -ErrorAction SilentlyContinue
if ($s -and $s.Path -ne $Root) { throw "Share $Share exists but points to $($s.Path), not $Root. Not changed." }
if (-not $s) { New-SmbShare -Name $Share -Path $Root -ChangeAccess $Account -Description 'AAM trial NAS (dev PC)' | Out-Null }

Get-SmbShare -Name $Share | Format-Table Name, Path -AutoSize
Get-SmbShareAccess -Name $Share | Format-Table AccountName, AccessRight -AutoSize
Get-ChildItem $Root -Force | Format-Table Name, LastWriteTime -AutoSize
Write-Host "Done. Free space on C: $([math]::Round((Get-PSDrive C).Free/1GB,1)) GB"
