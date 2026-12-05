# t08b_cloud_blocked.ps1 - GCS blocked by a firewall rule, then unblocked.
# Purpose: row 7 against real GCS: the cloud pass fails (AAM-CLD-*), the NAS pass is unaffected, one mail goes out
# (SMTP is a different endpoint and stays up), and after unblocking the next run ends SUCCESS and the incident closes.
# The rule blocks OUTBOUND traffic to the addresses storage.googleapis.com and oauth2.googleapis.com resolve to now
# (v4 and v6), any port. TEST-VALIDITY NOTE: those are shared Google front-end addresses; other Google services on the
# box (and rclone, if it resolves a different front end) may be hit or missed. The script proves the block by a TCP
# connect test and the plan records it. A SYSTEM safety task (registered BEFORE the rule, StartWhenAvailable) removes
# the rule after 90 minutes so it cannot reach the 23:00 night. Only rules named "T21 block GCS*" are ever removed.
# Add-Block itself refuses outside 10:00-15:30 (also for -MidRun).
# Preconditions: 2.1 installed; cloud SUCCESS last night; no RUNNING/QUEUED row; a small set (t08 Generate -Set set3 -Files 2).
# Actions: Block | Run [-MidRun] | Unblock. Each acting call detaches (t21_status.ps1).
#   Run        a manual cloud run while blocked (waits up to 20 min, snapshot).
#   Run -MidRun starts the cloud run first and adds the rule when rclone is transferring (an in-flight upload).
param([Parameter(Mandatory)][ValidateSet('Block', 'Run', 'Unblock')][string]$Action, [switch]$MidRun, [switch]$Confirm, [switch]$Detached, [switch]$Foreground)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
if (Invoke-T21AutoDetach $MyInvocation $PSBoundParameters $Confirm.IsPresent) { return }
$rule = 'T21 block GCS'
$safety = 'T21_unblock_safety'
New-T21Evidence -Test "cloudblock_$($Action.ToLower())" | Out-Null
function Add-Block {
    $h = (Get-Date).Hour + (Get-Date).Minute / 60
    if ($h -lt 10 -or $h -gt 15.5) { throw 'Add-Block refused: only between 10:00 and 15:30 (the safety unblock is 90 minutes).' }
    $ips = @(); foreach ($hn in 'storage.googleapis.com', 'oauth2.googleapis.com') { $ips += [Net.Dns]::GetHostAddresses($hn) | ForEach-Object { $_.IPAddressToString } }
    $ips = $ips | Sort-Object -Unique
    # 1. the safety net first
    $a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -Command "Get-NetFirewallRule -DisplayName ''T21 block GCS*'' | Remove-NetFirewallRule"'
    $set = New-ScheduledTaskSettingsSet -StartWhenAvailable
    Register-ScheduledTask -TaskName $safety -Action $a -Trigger (New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(90)) -Settings $set -User 'SYSTEM' -RunLevel Highest -Force | Out-Null
    if (-not (Get-ScheduledTask -TaskName $safety -ErrorAction SilentlyContinue)) { throw 'Safety task not registered. No rule added.' }
    # 2. then the rule
    Write-T21Log "blocking: $($ips -join ', ')"
    try { New-NetFirewallRule -DisplayName $rule -Direction Outbound -Action Block -RemoteAddress $ips | Out-Null }
    catch { Unregister-ScheduledTask -TaskName $safety -Confirm:$false -ErrorAction SilentlyContinue; throw }
    foreach ($ip in $ips | Where-Object { $_ -notmatch ':' } | Select-Object -First 3) {
        $ok = $false
        try { $c = New-Object Net.Sockets.TcpClient; $iar = $c.BeginConnect($ip, 443, $null, $null); $ok = $iar.AsyncWaitHandle.WaitOne(4000) -and $c.Connected; $c.Close() } catch { $ok = $false }
        Write-T21Log "connect ${ip}:443 while blocked: $ok (must be False)"
    }
}
switch ($Action) {
  'Block' {
    if (-not (Show-T21Plan 'Block GCS' @('Register the 90 minute safety unblock FIRST, then resolve the GCS hosts and add the outbound block rule.') $Confirm)) { return }
    if (Get-NetFirewallRule -DisplayName $rule -ErrorAction SilentlyContinue) { throw 'Rule already exists.' }
    Add-Block
    Save-T21Snapshot -Label 'blocked' | Out-Null
  }
  'Run' {
    if (-not (Show-T21Plan 'Manual cloud run' @($(if ($MidRun) { 'Start the run, wait for rclone, then add the block rule.' } else { 'Start the run while blocked.' }), 'Wait up to 20 min; snapshot with doctor.') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is active or queued.' }
    if ($MidRun) {
        if (-not (Start-T21Run 'cloud')) { throw 'aam refused the run (see log).' }
        $end = (Get-Date).AddMinutes(6); $seen = $false
        while ((Get-Date) -lt $end -and -not $seen) { Start-Sleep 5; if (Get-Process rclone -ErrorAction SilentlyContinue) { $seen = $true } }
        if (-not $seen) { throw 'rclone never started.' }
        Start-Sleep 45
        if (-not (Get-NetFirewallRule -DisplayName $rule -ErrorAction SilentlyContinue)) { Add-Block }
    } else {
        if (-not (Get-NetFirewallRule -DisplayName $rule -ErrorAction SilentlyContinue)) { throw 'Block first.' }
        if (-not (Start-T21Run 'cloud')) { throw 'aam refused the run (see log).' }
    }
    [void](Wait-T21RunEnd -AppearSeconds 180 -MaxMinutes 20)
    Save-T21Snapshot -Label 'run_blocked' -Doctor | Out-Null
    Write-Host 'OBSERVE: cloud row FAILED or PARTIAL with an AAM-CLD code and a plain message; NAS target unaffected; one incident mail; dashboard banner. Then -Action Unblock.'
  }
  'Unblock' {
    if (-not (Show-T21Plan 'Unblock GCS and prove recovery' @('Remove the rule and the safety task.', 'Wait 3 minutes, manual cloud run, wait for the end, snapshot.') $Confirm)) { return }
    Get-NetFirewallRule -DisplayName "$rule*" -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    Unregister-ScheduledTask -TaskName $safety -Confirm:$false -ErrorAction SilentlyContinue
    Write-T21Log "rule removed: $(-not [bool](Get-NetFirewallRule -DisplayName "$rule*" -ErrorAction SilentlyContinue))"
    Start-Sleep 180
    if (Test-T21RunActive) { Write-T21Log 'A run is already active/queued (the scheduler retried): waiting for it.' } elseif (-not (Start-T21Run 'cloud')) { throw 'aam refused the run (see log).' }
    [void](Wait-T21RunEnd -AppearSeconds 180 -MaxMinutes 30)
    Save-T21Snapshot -Label 'unblocked' -Doctor | Out-Null
    Write-Host 'PASS: cloud run SUCCESS; the incident closes (one resolved mail); no duplicate failure mails.'
  }
}
