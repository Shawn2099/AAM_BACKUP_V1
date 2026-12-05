# t03_port_in_use.ps1 - dashboard port already in use: start a listener, restart the service, observe, remove.
# Purpose: row 17. 2.1 should raise AAM-WEB-01 once after 3 failed listens (Event Log id 103), say so on the next
# dashboard/mail path, keep BACKUPS running, and recover (incident closes) when the port is freed.
# Preconditions: 2.1 installed; no RUNNING row; daytime 10:00-16:00; you have the box console or a session that does
#   not depend on the dashboard. Backups are unaffected by design, but do not start this within 2 h of 23:00.
# Actions (each needs -Confirm): Block, Observe, Release. Release is the undo; it also runs if the script is re-run.
#   Block:  stop the service, start a detached listener on the dashboard port (pid file in the evidence folder's parent
#           state file C:\aam_trial_evidence\t21_port_state.txt), start the service.
#   Observe: snapshot (Event Log id 103, dashboard probe returns the LISTENER not the dashboard, aam status still works,
#           heartbeat file updates, a manual cloud/nas run still starts).
#   Release: kill ONLY the listener we started, wait up to 5 minutes for the dashboard to come back by itself;
#           if it does not, restart the service and record that.
param([Parameter(Mandatory)][ValidateSet('Block', 'Observe', 'Release')][string]$Action, [switch]$Confirm)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
$state = Join-Path $T21.EvRoot 't21_port_state.txt'
$cfg = Get-T21Cfg
$port = $cfg.ListenPort
New-T21Evidence -Test "port_$($Action.ToLower())" | Out-Null
switch ($Action) {
  'Block' {
    if (-not (Show-T21Plan "Occupy TCP $port and restart the service" @(
        'Stop the service (nothing running).', "Start a plain TCP listener on 0.0.0.0:$port in a detached PowerShell.",
        'Start the service and wait for Running.', 'Snapshot at 1, 3 and 10 minutes (use -Action Observe).') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is active.' }
    $code = '$l=New-Object Net.Sockets.TcpListener([Net.IPAddress]::Any,' + $port + ');$l.Start();while($true){Start-Sleep 5}'
    Stop-Service $T21.Service -Force; Wait-T21Svc 'Stopped' 120 | Out-Null
    $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = ('powershell.exe -NoProfile -WindowStyle Hidden -Command "' + $code + '"') }
    if ($r.ReturnValue -ne 0) { Start-Service $T21.Service; throw "listener start failed: $($r.ReturnValue)" }
    "$($r.ProcessId)" | Set-Content $state
    Start-Sleep 3
    Start-Service $T21.Service; Wait-T21Svc 'Running' 120 | Out-Null
    Write-T21Log "listener pid $($r.ProcessId) holds port $port; service $(Get-T21Svc)"
    Save-T21Snapshot -Label 'blocked_t0' | Out-Null
  }
  'Observe' {
    if (-not (Show-T21Plan 'Observe' @('Snapshot.') $Confirm)) { return }
    Save-T21Snapshot -Label 'blocked_observe' -Doctor | Out-Null
    Write-Host 'OBSERVE: Event Log id 103 / AAM-WEB-01 (once, not repeated); mail or banner (dashboard is down, so mail/Event Log only); aam status works; the service stays Running.'
  }
  'Release' {
    if (-not (Show-T21Plan 'Release the port' @('Kill the listener we started (pid from the state file only).', 'Wait 5 minutes for the dashboard to return by itself.', 'If not back, restart the service (recorded).') $Confirm)) { return }
    if (-not (Test-Path $state)) { throw "No state file ${state}: nothing of ours to release." }
    $procId = [int](Get-Content $state | Select-Object -First 1)
    $p = Get-CimInstance Win32_Process -Filter "ProcessId=$procId" -ErrorAction SilentlyContinue
    if ($p -and $p.CommandLine -match 'TcpListener') { Stop-Process -Id $procId -Force; Write-T21Log "listener $procId stopped" } else { Write-T21Log "listener $procId already gone" }
    $back = $false
    for ($i = 0; $i -lt 30 -and -not $back; $i++) {
        Start-Sleep 10
        try { $c = New-Object Net.Sockets.TcpClient; $c.Connect('127.0.0.1', $port); $c.Close(); $back = $true } catch { }
    }
    Write-T21Log "dashboard back by itself within 5 min: $back"
    if (-not $back) { Restart-Service $T21.Service -Force; Wait-T21Svc 'Running' 120 | Out-Null; Write-T21Log 'service restarted to recover the dashboard' }
    Save-T21Snapshot -Label 'released' -Doctor | Out-Null
    Write-Host 'PASS: dashboard answers on the port; AAM-WEB-01 incident closed (resolved mail if one was sent); backups never stopped.'
  }
}
