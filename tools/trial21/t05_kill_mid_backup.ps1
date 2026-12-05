# t05_kill_mid_backup.ps1 - stop AAM Backup during a running backup, restart, observe ABANDONED and the rerun (issue #28).
# Purpose: row 3/16 on the real build: kill the service process (like a crash) or stop the service (like shutdown),
# with a real rclone transfer in flight; the row must end ABANDONED (reason crash/stop), partial files must be handled,
# and the occurrence must be re-run and end SUCCESS. A crash counts as one of the 3 SCM recovery restarts in 24 h
# (recovery restarts at 60 s, 5 min, 15 min); do not repeat the Process mode more than twice a day.
# Preconditions: 2.1 installed; test data present (t08 Generate set1, 6 GB) so the cloud run lasts several minutes;
#   time 08:00-16:00; the last 24 h had no other kill/restart if you use -Mode Process.
# -RateSeconds N (T8 combined): measure the uplink for N s during the same upload, then kill. Actions: Kill (-Mode Process|Service) then Observe. Both need -Confirm. Undo: nothing to undo; if the service does
#   not come back by itself in 20 minutes, the script starts it and records that (that is a finding).
param([Parameter(Mandatory)][ValidateSet('Kill', 'Observe')][string]$Action,
      [ValidateSet('Process', 'Service')][string]$Mode = 'Process', [string]$Target = 'cloud', [int]$AfterSeconds = 90, [int]$RateSeconds = 0, [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
New-T21Evidence -Test "kill_$($Action.ToLower())_$($Mode.ToLower())" | Out-Null
switch ($Action) {
  'Kill' {
    if (-not (Show-T21Plan "Kill during a $Target run ($Mode)" @(
        "aam run backup --target $Target; wait until a run is active and rclone.exe exists, then $AfterSeconds s more.",
        'Snapshot (RUNNING row, partial files).', $(if ($Mode -eq 'Process') { 'taskkill /F the service process (Process mode)' } else { 'Stop-Service -Force (Service mode)' }),
        'If the service is not Running after 2 min, wait for SCM recovery (60 s); at 20 min start it by hand (a finding).',
        'Run -Action Observe 5, 35 and 60 minutes later.') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is already active or queued.' }
    if (-not (Start-T21Run $Target)) { throw 'aam refused the run (see log).' }
    $end = (Get-Date).AddMinutes(6); $seen = $false
    while ((Get-Date) -lt $end -and -not $seen) { Start-Sleep 5; if (Get-Process rclone -ErrorAction SilentlyContinue) { $seen = $true } }
    if (-not $seen) { throw 'rclone never started. Nothing killed. Check the test data and the run queue.' }
    if ($RateSeconds -gt 0) {
        # Combined with the cloud timing (T8): measure the uplink for $RateSeconds, then kill in the same upload.
        $nics = Get-NetAdapterStatistics | Where-Object { $_.SentBytes -gt 0 }
        $s0 = ($nics | Measure-Object SentBytes -Sum).Sum; $t0 = Get-Date
        Start-Sleep $RateSeconds
        $s1 = (Get-NetAdapterStatistics | Where-Object { $_.SentBytes -gt 0 } | Measure-Object SentBytes -Sum).Sum
        $sec = ((Get-Date) - $t0).TotalSeconds; $mib = (($s1 - $s0) / 1MB) / $sec
        Write-T21Log (("uplink rate over {0:N0} s (all adapters, includes other traffic): {1:N2} MiB/s = {2:N1} Mbit/s = {3:N1} GB/h" -f $sec, $mib, ($mib * 8.39), ($mib * 3600 / 1024)))
    } else { Start-Sleep $AfterSeconds }
    Save-T21Snapshot -Label 'before_kill' | Out-Null
    Write-T21Log "rclone alive: $((Get-Process rclone -ErrorAction SilentlyContinue | Measure-Object).Count) process(es); killing at $((Get-Date).ToString('s'))"
    if ($Mode -eq 'Process') {
        $procId = (Get-CimInstance Win32_Service -Filter "Name='$($T21.Service)'").ProcessId
        if (-not $procId) { throw 'Service process not found.' }
        $k = Invoke-T21Native -Exe 'taskkill.exe' -ArgList @('/F', '/PID', "$procId"); Write-T21Log "taskkill exit $($k.Exit): $($k.Out)"
    } else {
        Stop-Service $T21.Service -Force
    }
    Start-Sleep 5
    Write-T21Log "service state right after kill: $(Get-T21Svc); rclone left alive: $((Get-Process rclone -ErrorAction SilentlyContinue | Measure-Object).Count)"
    if ($Mode -eq 'Service') { Start-Sleep 30; Start-Service $T21.Service }
    if (-not (Wait-T21Svc 'Running' 1200)) { Start-Service $T21.Service; Write-T21Log 'FINDING: service did not recover alone within 20 min; started by hand' }
    Write-T21Log "service Running again at $((Get-Date).ToString('s'))"
    Save-T21Snapshot -Label 'after_restart' | Out-Null
  }
  'Observe' {
    if (-not (Show-T21Plan 'Observe the sweep and the rerun' @('Snapshot with doctor.') $Confirm)) { return }
    Save-T21Snapshot -Label 'observe' -Doctor | Out-Null
    Write-Host 'PASS: the killed row is ABANDONED (reason crash or stop, not left RUNNING); a new row for the same occurrence is queued and ends SUCCESS (a restart is retried after about 30 min, P219); no leftover .partial files on the destination after the rerun; no duplicate or failure mail beyond one; Event Log has the service stop/start (7031 after a kill).'
  }
}
