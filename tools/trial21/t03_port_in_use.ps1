# t03_port_in_use.ps1 - dashboard port already in use: start a listener, restart the service, observe, remove.
# Purpose: row 17. 2.1 should raise AAM-WEB-01 once after 3 failed listens (Event Log id 103), say so on the next
# dashboard/mail path, keep BACKUPS running, and recover (incident closes) when the port is freed.
# Preconditions: 2.1 installed; no RUNNING/QUEUED row; daytime 10:00-16:00; you have the box console or a session that
#   does not depend on the dashboard. Backups are unaffected by design, but do not start this within 2 h of 23:00.
# Actions (each needs -Confirm): Block, Observe, Release. Release is the undo. Block refuses while a state file with a
#   live listener exists (re-run of Block); Release can be run again any time and only kills the listener whose pid and
#   command line match the state file.
#   Block:  stop the service, start a detached listener on the dashboard port (pid in C:\aam_trial_evidence\t21_port_state.txt),
#           start the service (also when anything fails in between).
#   Observe: snapshot (Event Log id 103, dashboard probe returns the LISTENER not the dashboard, aam status still works).
#   Release: kill ONLY the listener we started, wait up to 5 minutes for the dashboard to come back by itself;
#           if it does not, restart the service and record that.
param([Parameter(Mandatory)][ValidateSet('Block', 'Observe', 'Release')][string]$Action, [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if ($Action -eq 'Block') { Assert-T21NotQuiet }   # Observe and the undo (Release) are allowed in the quiet window
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
$state = Join-Path $T21.EvRoot 't21_port_state.txt'
$cfg = Get-T21Cfg
$port = $cfg.ListenPort
New-T21Evidence -Test "port_$($Action.ToLower())" | Out-Null
function Get-OurListener {
    if (-not (Test-Path $state)) { return $null }
    $procId = [int](Get-Content $state | Select-Object -First 1)
    $p = Get-CimInstance Win32_Process -Filter "ProcessId=$procId" -ErrorAction SilentlyContinue
    if ($p -and $p.CommandLine -match 'TcpListener') { return $p } else { return $null }
}
switch ($Action) {
  'Block' {
    if (-not (Show-T21Plan "Occupy TCP $port and restart the service" @(
        'Stop the service (nothing running).', "Start a plain TCP listener on 0.0.0.0:$port in a detached PowerShell.",
        'Start the service and wait for Running.', 'Snapshot at 1, 3 and 10 minutes (use -Action Observe).') $Confirm)) { return }
    if (Get-OurListener) { throw 'A listener of ours is already running (state file). Run -Action Release first.' }
    if (Test-T21RunActive) { throw 'A run is active or queued.' }
    $code = '$l=New-Object Net.Sockets.TcpListener([Net.IPAddress]::Any,' + $port + ');$l.Start();while($true){Start-Sleep 5}'
    try {
        Stop-T21Svc
        $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = ('powershell.exe -NoProfile -WindowStyle Hidden -Command "' + $code + '"') }
        if ($r.ReturnValue -ne 0) { throw "listener start failed: $($r.ReturnValue)" }
        "$($r.ProcessId)" | Set-Content $state
        Start-Sleep 3
        Write-T21Log "listener pid $($r.ProcessId) holds port $port"
    } finally { Start-T21Svc }
    Write-T21Log "service $(Get-T21Svc)"
    Save-T21Snapshot -Label 'blocked_t0' | Out-Null
  }
  'Observe' {
    if (-not (Show-T21Plan 'Observe' @('Snapshot.') $Confirm)) { return }
    Save-T21Snapshot -Label 'blocked_observe' -Doctor | Out-Null
    Write-Host 'OBSERVE: Event Log id 103 / AAM-WEB-01 (once, not repeated); mail or banner (dashboard is down, so mail/Event Log only); aam status works; the service stays Running.'
  }
  'Release' {
    if (-not (Show-T21Plan 'Release the port' @('Kill the listener we started (pid and command line must match the state file).', 'Wait 5 minutes for the dashboard to return by itself.', 'If not back, restart the service (recorded).') $Confirm)) { return }
    $p = Get-OurListener
    if ($p) { Stop-Process -Id $p.ProcessId -Force; Write-T21Log "listener $($p.ProcessId) stopped" } else { Write-T21Log 'no listener of ours is running (already released).' }
    $back = $false
    for ($i = 0; $i -lt 30 -and -not $back; $i++) {
        Start-Sleep 10
        try { $c = New-Object Net.Sockets.TcpClient; $c.Connect('127.0.0.1', $port); $c.Close(); $back = $true } catch { }
    }
    Write-T21Log "dashboard back by itself within 5 min: $back"
    if (-not $back) {
        if (Test-T21RunActive) { Write-T21Log 'dashboard not back and a run is active or queued: waiting for it to end before any restart.'; [void](Wait-T21RunEnd -AppearSeconds 5 -MaxMinutes 60) }
        if (Test-T21RunActive) { Write-T21Log 'run still active: NOT restarting. Restart by hand later.' }
        else { try { Stop-T21Svc } finally { Start-T21Svc }; Write-T21Log 'service restarted to recover the dashboard (a finding: it did not recover alone)' }
    }
    Save-T21Snapshot -Label 'released' -Doctor | Out-Null
    Write-Host 'PASS: dashboard answers on the port; AAM-WEB-01 incident closed (resolved mail if one was sent); backups never stopped.'
  }
}
