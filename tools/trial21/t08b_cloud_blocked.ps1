# t08b_cloud_blocked.ps1 - GCS blocked by a firewall rule, then unblocked.
# Purpose: row 7 against real GCS: the cloud pass fails (AAM-CLD-*), the NAS pass is unaffected, one mail goes out
# (SMTP is a different endpoint and stays up), and after unblocking the next run ends SUCCESS and the incident closes.
# The rule blocks OUTBOUND traffic to the addresses storage.googleapis.com resolves to now (v4 and v6) on any port.
# A SYSTEM safety task removes the rule after 90 minutes so it cannot reach the 23:00 night. Only rules named
# "T21 block GCS*" are ever removed.
# Preconditions: 2.1 installed; cloud SUCCESS last night; no RUNNING row; time 10:00-15:30.
# Actions: Block | Run [-MidRun] | Unblock. Block/Unblock need -Confirm.
#   Run        a manual cloud run while blocked (starts the run, waits up to 20 min, snapshot).
#   Run -MidRun (needs a set from t08: Generate set2 1 GB) starts the cloud run first and adds the rule when rclone is
#              transferring (proves the failure and recovery of an in-flight upload).
param([Parameter(Mandatory)][ValidateSet('Block', 'Run', 'Unblock')][string]$Action, [switch]$MidRun, [switch]$Confirm)
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
Assert-T21NotQuiet
$rule = 'T21 block GCS'
$safety = 'T21_unblock_safety'
New-T21Evidence -Test "cloudblock_$($Action.ToLower())" | Out-Null
function Add-Block {
    $ips = @(); foreach ($h in 'storage.googleapis.com', 'oauth2.googleapis.com') { $ips += [Net.Dns]::GetHostAddresses($h) | ForEach-Object { $_.IPAddressToString } }
    $ips = $ips | Sort-Object -Unique
    Write-T21Log "blocking: $($ips -join ', ')"
    New-NetFirewallRule -DisplayName $rule -Direction Outbound -Action Block -RemoteAddress $ips | Out-Null
    $a = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -Command "Get-NetFirewallRule -DisplayName ''T21 block GCS*'' | Remove-NetFirewallRule"'
    Register-ScheduledTask -TaskName $safety -Action $a -Trigger (New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(90)) -User 'SYSTEM' -RunLevel Highest -Force | Out-Null
    foreach ($ip in $ips | Where-Object { $_ -notmatch ':' } | Select-Object -First 3) {
        try { $c = New-Object Net.Sockets.TcpClient; $iar = $c.BeginConnect($ip, 443, $null, $null); $ok = $iar.AsyncWaitHandle.WaitOne(4000) -and $c.Connected; $c.Close() } catch { $ok = $false }
        Write-T21Log "connect $ip`:443 while blocked: $ok (must be False)"
    }
}
switch ($Action) {
  'Block' {
    if (-not (Show-T21Plan 'Block GCS' @('Resolve the GCS hosts, add the outbound block rule, register the 90 minute safety unblock.') $Confirm)) { return }
    if (Get-NetFirewallRule -DisplayName $rule -ErrorAction SilentlyContinue) { throw 'Rule already exists.' }
    Add-Block
    Save-T21Snapshot -Label 'blocked' | Out-Null
  }
  'Run' {
    if (-not (Show-T21Plan 'Manual cloud run' @($(if ($MidRun) { 'Start the run, wait for rclone, then add the block rule.' } else { 'Start the run while blocked.' }), 'Wait up to 20 min; snapshot with doctor.') $Confirm)) { return }
    if (Test-T21RunActive) { throw 'A run is active.' }
    if ($MidRun) {
        Write-T21Log ((& $T21.Aam run backup --target cloud 2>&1) | Out-String)
        $end = (Get-Date).AddMinutes(6); $seen = $false
        while ((Get-Date) -lt $end -and -not $seen) { Start-Sleep 5; if (Get-Process rclone -ErrorAction SilentlyContinue) { $seen = $true } }
        if (-not $seen) { throw 'rclone never started.' }
        Start-Sleep 45
        if (-not (Get-NetFirewallRule -DisplayName $rule -ErrorAction SilentlyContinue)) { Add-Block }
    } else {
        if (-not (Get-NetFirewallRule -DisplayName $rule -ErrorAction SilentlyContinue)) { throw 'Block first.' }
        Write-T21Log ((& $T21.Aam run backup --target cloud 2>&1) | Out-String)
    }
    Start-Sleep 70
    $end = (Get-Date).AddMinutes(20); while ((Get-Date) -lt $end) { if (-not (Test-T21RunActive)) { break }; Start-Sleep 20 }
    Save-T21Snapshot -Label 'run_blocked' -Doctor | Out-Null
    Write-Host 'OBSERVE: cloud row FAILED or PARTIAL with an AAM-CLD code and a plain message; NAS target unaffected; one incident mail; dashboard banner. Then -Action Unblock.'
  }
  'Unblock' {
    if (-not (Show-T21Plan 'Unblock GCS and prove recovery' @('Remove the rule and the safety task.', 'Wait 3 minutes, manual cloud run, wait for the end, snapshot.') $Confirm)) { return }
    Get-NetFirewallRule -DisplayName "$rule*" -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    Unregister-ScheduledTask -TaskName $safety -Confirm:$false -ErrorAction SilentlyContinue
    Write-T21Log "rule removed: $(-not [bool](Get-NetFirewallRule -DisplayName "$rule*" -ErrorAction SilentlyContinue))"
    Start-Sleep 180
    Write-T21Log ((& $T21.Aam run backup --target cloud 2>&1) | Out-String)
    Start-Sleep 70
    $end = (Get-Date).AddMinutes(30); while ((Get-Date) -lt $end) { if (-not (Test-T21RunActive)) { break }; Start-Sleep 20 }
    Save-T21Snapshot -Label 'unblocked' -Doctor | Out-Null
    Write-Host 'PASS: cloud run SUCCESS; the incident closes (one resolved mail); no duplicate failure mails.'
  }
}
