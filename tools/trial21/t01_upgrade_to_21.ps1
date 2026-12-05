# t01_upgrade_to_21.ps1 - upgrade the real trial install 2.0.3 -> 2.1 by REUSING the existing upgrade script.
# It wraps tools\trial\upgrade_real_night7.ps1 (the one with -AllowNightWindow/-ReplacePrev, commit 1a5258bc on
# aam-rclone-go). Copy that script, upgrade_common.ps1 and upgrade_db_query.py into one folder on the box, then:
#   t01_upgrade_to_21.ps1 -UpgradeDir C:\v2trial\upg21 -Installer C:\v2trial_stage\AAMBackupSetup-2.1.0.exe `
#       -InstallerSha256 <hex> -NewAamSha256 <hex of dist\aam.exe of 2.1> [-ReplacePrev] [-Confirm]
# Without -Confirm it runs the upgrade script's own dry run (read-only go/no-go). Time window: 10:00-12:30 (the upgrade
# script refuses otherwise). Preconditions: morning check of the last night done and clean; no RUNNING row.
# The upgrade runs the INSTALLED 2.0.3 aam.exe (#58), so its report is 2.0.3's.
# Undo: t01b_rollback_to_203.ps1.
param(
    [Parameter(Mandatory)][string]$UpgradeDir, [Parameter(Mandatory)][string]$Installer,
    [Parameter(Mandatory)][string]$InstallerSha256, [Parameter(Mandatory)][string]$NewAamSha256,
    [switch]$ReplacePrev, [switch]$Confirm
)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
$up = Join-Path $UpgradeDir 'upgrade_real_night7.ps1'
if (-not (Test-Path $up)) { throw "Missing $up" }
if (-not (Select-String -Path $up -Pattern 'AllowNightWindow' -Quiet)) { throw 'The upgrade script is the old one (no -AllowNightWindow/-ReplacePrev). Use tools\trial from aam-rclone-go 1a5258bc or later.' }
New-T21Evidence -Test 'upgrade' | Out-Null
$h203 = Get-T21Hash $T21.Aam
Write-T21Log "2.0.3 aam.exe sha256 before upgrade: $h203 (record it: the rollback check compares to it)"
Set-Content (Join-Path $global:T21Ev 'aam_203_sha256.txt') $h203
Save-T21Snapshot -Label 'before_upgrade' -Doctor | Out-Null
$a = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $up, '-Installer', $Installer, '-InstallerSha256', $InstallerSha256, '-NewAamSha256', $NewAamSha256, '-MorningCheckDone')
if ($ReplacePrev) { $a += '-ReplacePrev' }
if ($Confirm) { $a += '-Confirm' }
if (-not (Show-T21Plan 'Upgrade 2.0.3 -> 2.1 through upgrade_real_night7.ps1' @(
    'Dry run of the upgrade script (go/no-go, read-only) when -Confirm is absent.',
    'With -Confirm: it stops the service, keeps aam.exe.prev, swaps files, starts the service (about 2 min), post-checks about 5 min.',
    'Afterwards run t01c_post_checks.ps1 -Expect 2.1 -NewAamSha256 <hex>.') $true)) { }
Push-Location $UpgradeDir
try { & powershell.exe @a } finally { Pop-Location }
Write-T21Log "upgrade script exit code: $LASTEXITCODE"
Write-Host "Next: t01c_post_checks.ps1 -Expect 2.1 -ExpectSha256 $NewAamSha256. If any check FAILS: t01b_rollback_to_203.ps1 -Confirm."
