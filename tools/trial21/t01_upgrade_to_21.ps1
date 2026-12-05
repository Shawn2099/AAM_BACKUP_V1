# t01_upgrade_to_21.ps1 - upgrade the real trial install 2.0.3 -> 2.1 by REUSING the existing upgrade script.
# It wraps tools\trial\upgrade_real_night7.ps1 (the one with -AllowNightWindow/-ReplacePrev, commit 1a5258bc on
# aam-rclone-go). Copy that script, upgrade_common.ps1 and upgrade_db_query.py into one folder on the box, then:
#   t01_upgrade_to_21.ps1 -UpgradeDir C:\v2trial\upg21 -Installer C:\v2trial_stage\AAMBackupSetup-2.1.0.exe `
#       -InstallerSha256 <hex> -NewAamSha256 <hex of dist\aam.exe of 2.1> -MorningCheckDone [-ReplacePrev] [-Confirm]
# Without -Confirm it runs the upgrade script's own dry run (read-only go/no-go) in the foreground. With -Confirm this
# wrapper detaches (log + t21_status.ps1); the upgrade script itself also detaches its worker. Time window: 10:00-12:30.
# -MorningCheckDone is YOUR statement that the last night was checked and clean (it is passed on only when you give it).
# The upgrade runs the INSTALLED 2.0.3 aam.exe (#58), so its report is 2.0.3's. Undo: t01b_rollback_to_203.ps1.
param(
    [Parameter(Mandatory)][string]$UpgradeDir, [Parameter(Mandatory)][string]$Installer,
    [Parameter(Mandatory)][string]$InstallerSha256, [Parameter(Mandatory)][string]$NewAamSha256,
    [switch]$MorningCheckDone, [switch]$ReplacePrev, [switch]$Confirm, [switch]$Detached, [switch]$Foreground
)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
$up = Join-Path $UpgradeDir 'upgrade_real_night7.ps1'
if (-not (Test-Path $up)) { throw "Missing $up" }
if (-not (Select-String -Path $up -Pattern 'AllowNightWindow' -Quiet)) { throw 'The upgrade script is the old one (no -AllowNightWindow/-ReplacePrev). Use tools\trial from aam-rclone-go 1a5258bc or later.' }
New-T21Evidence -Test 'upgrade' | Out-Null
$h203 = Get-T21Hash $T21.Aam
Write-T21Log "aam.exe sha256 before upgrade: $h203 (when this is 2.0.3, record it: the rollback check compares to it)"
Set-Content (Join-Path $global:T21Ev 'aam_203_sha256.txt') $h203
Save-T21Snapshot -Label 'before_upgrade' -Doctor | Out-Null
$a = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $up, '-Installer', $Installer, '-InstallerSha256', $InstallerSha256, '-NewAamSha256', $NewAamSha256)
if ($MorningCheckDone) { $a += '-MorningCheckDone' }
if ($ReplacePrev) { $a += '-ReplacePrev' }
if ($Confirm) { $a += '-Confirm' }
Write-T21Log ("calling upgrade_real_night7.ps1 " + $(if ($Confirm) { 'WITH -Confirm' } else { '(dry run, read-only go/no-go)' }))
Push-Location $UpgradeDir
try { $r = Invoke-T21Native -Exe 'powershell.exe' -ArgList $a } finally { Pop-Location }
$r.Out | Set-Content (Join-Path $global:T21Ev 'upgrade_script_output.txt'); $r.Out
Write-T21Log "upgrade script exit code: $($r.Exit)"
Write-Host "Next: t01c_post_checks.ps1 -ExpectSha256 $NewAamSha256. If any check FAILS: t01b_rollback_to_203.ps1 -Confirm."
if ($r.Exit -ne 0) { throw "upgrade script exit $($r.Exit)" }
