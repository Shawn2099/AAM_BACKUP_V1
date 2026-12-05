# t21_schedule.ps1 - move the two schedule lines of config.toml to a time close by, and put them back.
# Owner rule 2026-12-05: every trial test runs in the daytime with the schedule 5-10 minutes ahead.
# Only the [nas] and [cloud] "schedule" lines change. The night window is NOT changed (config validate refuses
# a daytime window; a run outside the window is only a warning).
# Actions (each needs -Confirm; without it the plan is printed and nothing changes):
#   Set     -NasMinutes 5 -CloudMinutes 10 : copy config.toml to config.toml.orig (refuses if one exists), write
#           "daily HH:MM" = now + N minutes (box local time, IST) into the two lines. No restart here. The
#           service reads config.toml only at start (app/lifecycle.go), so RESTART it yourself when nothing runs.
#   Restore : copy config.toml.orig back, compare sha256 with the saved hash, delete the .orig only after the match,
#           then print `aam status` (expect the normal next due times: cloud 21:45, NAS 21:46 on the trial box).
# PowerShell 5.1 safe, ASCII only.
param([Parameter(Mandatory)][ValidateSet('Set', 'Restore')][string]$Action,
      [int]$NasMinutes = 5, [int]$CloudMinutes = 10, [switch]$Confirm)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
$cfgPath = Join-Path $T21.Root 'config.toml'
$orig = $cfgPath + '.orig'
$hashFile = $cfgPath + '.orig.sha256'
if ($Action -eq 'Set') {
    $nasT = (Get-Date).AddMinutes($NasMinutes).ToString('HH:mm')
    $cldT = (Get-Date).AddMinutes($CloudMinutes).ToString('HH:mm')
    if (-not (Show-T21Plan -Title 'Set near schedule' -Steps @("copy config.toml to config.toml.orig", "[nas] schedule = daily $nasT", "[cloud] schedule = daily $cldT") -Confirmed $Confirm.IsPresent)) { return }
    if (Test-Path -LiteralPath $orig) { throw "config.toml.orig exists: a test is still open. Run -Action Restore first." }
    if (Test-T21RunActive) { throw 'a run is active or queued; wait for it to end' }
    New-T21Evidence -Test 'schedule_set' | Out-Null
    Copy-Item -LiteralPath $cfgPath -Destination $orig
    Set-Content -LiteralPath $hashFile -Value (Get-T21Hash $cfgPath) -Encoding ASCII
    $lines = Get-Content -LiteralPath $cfgPath
    $sec = ''
    $out = foreach ($l in $lines) {
        if ($l -match '^\s*\[(\w+)\]') { $sec = $Matches[1] }
        if ($l -match '^\s*schedule\s*=' -and $sec -eq 'nas') { "schedule = `"daily $nasT`"" }
        elseif ($l -match '^\s*schedule\s*=' -and $sec -eq 'cloud') { "schedule = `"daily $cldT`"" }
        else { $l }
    }
    Set-Content -LiteralPath $cfgPath -Value $out -Encoding UTF8
    Write-T21Log "schedule set: NAS $nasT, cloud $cldT (original saved, sha256 in config.toml.orig.sha256)"
    Write-Host (Invoke-T21Aam @('config', 'validate')).Out
}
else {
    if (-not (Show-T21Plan -Title 'Restore schedule' -Steps @('copy config.toml.orig back', 'verify sha256', 'show aam status') -Confirmed $Confirm.IsPresent)) { return }
    if (-not (Test-Path -LiteralPath $orig)) { throw 'no config.toml.orig: nothing to restore' }
    New-T21Evidence -Test 'schedule_restore' | Out-Null
    Copy-Item -LiteralPath $orig -Destination $cfgPath -Force
    $want = (Get-Content -LiteralPath $hashFile -TotalCount 1).Trim()
    $got = Get-T21Hash $cfgPath
    if ($got -ne $want) { throw "sha256 differs after restore (want $want, got $got); .orig kept" }
    Remove-Item -LiteralPath $orig, $hashFile
    Write-T21Log "config.toml restored, sha256 $got matches"
    Write-Host (Invoke-T21Aam @('status')).Out
}
