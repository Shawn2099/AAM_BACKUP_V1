# t01b_rollback_to_203.ps1 - roll the real trial install back from 2.1 to 2.0.3 (issue #27) and verify.
# Purpose: prove `aam rollback` puts the 2.0.3 binary back and the service runs it, with settings and data kept.
# Preconditions: 2.1 installed through t01 (aam.exe.prev is the 2.0.3 build); NO 2.1-only setting changed in config.toml
#   (window.start/end, notifications.time_limit_nights, network.proxy at their defaults) or 2.1 REFUSES the rollback
#   by design (P268: that refusal is also a PASS of the guard; then restore the defaults on the dashboard and retry);
#   no RUNNING/QUEUED row. Time: 10:00-17:00, never 22:30-03:00.
# Without -Confirm: plan only (foreground). With -Confirm it detaches (log + t21_status.ps1).
#   t01b_rollback_to_203.ps1 -Expect203Sha256 <hex from evidence aam_203_sha256.txt> [-UseUpgradeScript <dir>] [-Confirm]
# Undo: upgrade again with t01_upgrade_to_21.ps1 -ReplacePrev (the rollback leaves the 2.1 build as aam.exe.prev).
param([Parameter(Mandatory)][string]$Expect203Sha256, [string]$UseUpgradeScript = '', [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
New-T21Evidence -Test 'rollback' | Out-Null
$prev = Get-T21Hash ($T21.Aam + '.prev')
$ok = Show-T21Plan 'Rollback 2.1 -> 2.0.3' @(
    "Check aam.exe.prev sha256 ($prev) equals the recorded 2.0.3 hash ($Expect203Sha256).",
    'Check no run is active or queued and config.toml has no 2.1-only setting off its default.',
    'Run: aam.exe rollback (or upgrade_real_night7.ps1 -Rollback -Confirm when -UseUpgradeScript is given).',
    'Wait for the service Running; compare aam.exe sha256 to the 2.0.3 hash; aam status; Event Log; dashboard login.',
    'Check config.toml hash unchanged and no maintenance.flag.') $Confirm
if (-not $ok) { return }
if ($prev -ne $Expect203Sha256.ToUpper()) { throw 'aam.exe.prev is not the recorded 2.0.3 build. Stop. Nothing changed.' }
if (Test-T21RunActive) { throw 'A run is active or queued. Wait for it to end.' }
$cfgBefore = Get-T21Hash (Join-Path $T21.Root 'config.toml')
Save-T21Snapshot -Label 'before_rollback' | Out-Null
if ($UseUpgradeScript) {
    $r = Invoke-T21Native -Exe 'powershell.exe' -ArgList @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', (Join-Path $UseUpgradeScript 'upgrade_real_night7.ps1'), '-Rollback', '-EvidenceDir', $global:T21Ev, '-Confirm')
    $v = Get-T21UpgradeVerdict -StatusFile (Join-Path $global:T21Ev 'status.txt') -WaitMinutes 15
    Write-T21Log ('rollback status: ' + ($v.Text -replace '\r?\n', ' | '))
    if (-not $v.Ok) { Write-T21Log 'ROLLBACK NOT CONFIRMED by the upgrade script status (the hash check below decides).' }
} else {
    $r = Invoke-T21Aam @('rollback')
}
$r.Out | Set-Content (Join-Path $global:T21Ev 'rollback_output.txt'); $r.Out
Write-T21Log "rollback exit code: $($r.Exit) (a P268 refusal is exit non-zero with nothing changed: that is a PASS of the guard)"
$up = Wait-T21Svc 'Running' 180
$now = Get-T21Hash $T21.Aam
Write-T21Log "service running: $up; aam.exe sha256 now $now; 2.0.3 hash expected $Expect203Sha256"
Write-T21Log "config.toml hash unchanged: $((Get-T21Hash (Join-Path $T21.Root 'config.toml')) -eq $cfgBefore)"
Write-T21Log "maintenance.flag present: $(Test-Path (Join-Path $T21.Root 'run\maintenance.flag')) (must be False)"
Save-T21Snapshot -Label 'after_rollback' -Doctor | Out-Null
if ($up -and $now -eq $Expect203Sha256.ToUpper()) { Write-Host 'PASS: service runs the 2.0.3 binary.' } else { Write-Host 'FAIL (or refused by design): see steps.log; do NOT start other tests.' }
