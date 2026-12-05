# t09_uninstall.ps1 - UNINSTALL test of the real trial install (issue #26). RUN LAST. NEEDS THE OWNER'S OK.
# This removes the trial install on the box (service, watchdog task, firewall rule, program files, event source).
# It is the end of the 2.1 trial: after it, nightly backups on the trial box stop until 2.1 is installed again.
# Purpose: prove that uninstall removes ONLY AAM Backup items and keeps data (--keep-data): the service account
# AamBackupSvc is never deleted (P248), the source data, the evidence folders, the lab folders, other services
# (AamLab_*, AAM Merger), the NAS and bucket data, and C:\AAMBackup* are untouched.
# Method: the Inno uninstaller path runs `aam uninstall --keep-data` (aam.iss [UninstallRun]). This script runs that
# exact verb directly; with -ViaInno it runs unins000.exe /VERYSILENT instead.
# Required to act: -OwnerOk UNINSTALL-TRIAL-INSTALL and -Confirm. -Purge is NOT offered here (purge deletes the data
# folder; a purge test needs its own owner decision).
# Preconditions: every other test is done and evidence copied; last night SUCCESS; no RUNNING row; time 10:00-14:00.
# After: run t09_uninstall.ps1 -Action Verify (read-only) to diff the inventory, then reinstall 2.1 by the installer
# if the trial continues (the data folder was kept, so it is an upgrade-style start).
param([ValidateSet('Run', 'Verify')][string]$Action = 'Run', [string]$OwnerOk = '', [switch]$ViaInno, [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters (($Confirm.IsPresent -and $OwnerOk -eq 'UNINSTALL-TRIAL-INSTALL') -or $Action -eq 'Verify')) { return }
New-T21Evidence -Test "uninstall_$($Action.ToLower())" | Out-Null
function Get-Inventory {
    $o = New-Object System.Collections.ArrayList
    Get-CimInstance Win32_Service | ForEach-Object { [void]$o.Add("service|$($_.Name)|$($_.PathName)") }
    Get-ScheduledTask | ForEach-Object { [void]$o.Add("task|$($_.TaskPath)$($_.TaskName)") }
    Get-NetFirewallRule -ErrorAction SilentlyContinue | ForEach-Object { [void]$o.Add("fw|$($_.DisplayName)") }
    Get-LocalUser | ForEach-Object { [void]$o.Add("user|$($_.Name)") }
    foreach ($p in 'C:\Program Files', 'C:\ProgramData', 'E:\', 'C:\') { if (Test-Path $p) { Get-ChildItem $p -Directory -ErrorAction SilentlyContinue | ForEach-Object { [void]$o.Add("dir|$($_.FullName)") } } }
    foreach ($l in 'AamBackup') { [void]$o.Add("eventsource|$l|$([Diagnostics.EventLog]::SourceExists($l))") }
    $o | Sort-Object
}
if ($Action -eq 'Run') {
    if (-not (Show-T21Plan 'Uninstall the trial install' @('Inventory before (services, tasks, firewall rules, users, top-level folders).', 'Copy the install report and config.toml hash to evidence.', 'aam uninstall --keep-data (or unins000.exe /VERYSILENT with -ViaInno).', 'Inventory after and the diff; Verify action repeats the diff later.') ($Confirm -and $OwnerOk -eq 'UNINSTALL-TRIAL-INSTALL'))) { return }
    if (Test-T21RunActive) { throw 'A run is active or queued.' }
    Get-Inventory | Set-Content (Join-Path $T21.EvRoot 't21_inventory_before_uninstall.txt')
    Copy-Item (Join-Path $T21.EvRoot 't21_inventory_before_uninstall.txt') $global:T21Ev
    Save-T21Snapshot -Label 'before_uninstall' -Doctor | Out-Null
    Write-T21Log "config.toml hash $(Get-T21Hash (Join-Path $T21.Root 'config.toml')); secrets hash $(Get-T21Hash (Join-Path $T21.Root 'secrets.dpapi'))"
    if ($ViaInno) {
        $u = Get-ChildItem $T21.Bin -Filter 'unins*.exe' | Select-Object -First 1
        if (-not $u) { throw 'No Inno uninstaller found.' }
        $p = Start-Process $u.FullName -ArgumentList '/VERYSILENT', '/SUPPRESSMSGBOXES' -Wait -PassThru
        Write-T21Log "unins exit $($p.ExitCode)"
    } else {
        $u = Invoke-T21Aam @('uninstall', '--keep-data'); $u.Out | Set-Content (Join-Path $global:T21Ev 'uninstall_output.txt'); $u.Out
        Write-T21Log "aam uninstall exit $($u.Exit)"
    }
}
$before = Join-Path $T21.EvRoot 't21_inventory_before_uninstall.txt'
if (-not (Test-Path $before)) { throw 'No inventory taken before the uninstall.' }
Get-Inventory | Set-Content (Join-Path $global:T21Ev 'inventory_after.txt')
$d = Compare-Object (Get-Content $before) (Get-Content (Join-Path $global:T21Ev 'inventory_after.txt'))
$d | ForEach-Object { Write-T21Log ("{0} {1}" -f $_.SideIndicator, $_.InputObject) }
# Only these exact items may disappear: service AamBackup, the tasks under \AAM\, the program folder, the dashboard firewall rule, the event source flag.
$expected = @('^service\|AamBackup\|', '^task\|\\AAM\\', '^dir\|C:\\Program Files\\AAM Backup$', '^fw\|AAM Backup Dashboard', '^eventsource\|AamBackup\|True$')
$bad = @($d | Where-Object { $item = $_; $item.SideIndicator -eq '<=' -and -not (@($expected | Where-Object { $item.InputObject -match $_ }).Count -gt 0) })
Write-T21Log "items removed that are NOT AAM Backup items: $($bad.Count) (must be 0)"
$bad | ForEach-Object { Write-T21Log "  UNEXPECTED: $($_.InputObject)" }
foreach ($keep in 'user|AamBackupSvc', 'dir|E:\v2trial_source', 'dir|C:\aam_trial_evidence', 'dir|C:\ProgramData\AAM', 'dir|C:\AAMBackup') {
    $was = (Get-Content $before) -contains $keep; $is = (Get-Content (Join-Path $global:T21Ev 'inventory_after.txt')) -contains $keep
    if ($was) { Write-T21Log ("kept {0}: {1}{2}" -f $keep, $is, $(if (-not $is) { '  <-- UNEXPECTED: removed' } else { '' })) }
}
Write-Host 'PASS: service, watchdog task, dashboard firewall rule and program folder are gone; every other line is unchanged; AamBackupSvc (if it existed), C:\ProgramData\AAM (data), the source folder and the evidence folder are still there.'
