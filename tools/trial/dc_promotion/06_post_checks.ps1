# 06_post_checks.ps1 - the AAM Backup checks after the promotion. Read-only except: it can start two Run Backup Now
# jobs (-RunBackups), which is the normal product action. Run on the box after 05, elevated.
# Writes a PASS/FAIL table to C:\aam_trial_evidence\dc_promotion_<date>\post_checks.csv. Exit 1 on any FAIL.
# Checks: service, watchdog task, aam version, doctor as SYSTEM, status, aam check (mail, NAS, cloud), the AD paths
# rows, the certificate SAN, the dashboard port on the FQDN, then (-RunBackups) NAS and cloud runs end SUCCESS.
param([switch]$RunBackups, [int]$RunMaxMinutes = 45)
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun '06_post_checks'
Assert-Elevated
$s = Get-DcState
$R = New-Object System.Collections.ArrayList
$fqdn = if ($s.fqdn) { [string]$s.fqdn } else { (Get-CimInstance Win32_ComputerSystem).DNSHostName + '.' + $script:DomainName }

$svc = Get-Service $script:ServiceName
Add-Result $R 'service_running' $(if ($svc.Status -eq 'Running') { 'PASS' } else { 'FAIL' }) "$($svc.Status) start type $($svc.StartType)"
$q = Get-CimInstance Win32_Service -Filter "Name='$($script:ServiceName)'"
Add-Result $R 'service_account' $(if ($q.StartName -eq 'LocalSystem') { 'PASS' } else { 'FAIL' }) $q.StartName
$wd = Get-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog'
$wdi = $wd | Get-ScheduledTaskInfo
Add-Result $R 'watchdog_task' $(if ($wd.State -ne 'Disabled' -and $wdi.LastTaskResult -in 0, 267009, 267011) { 'PASS' } else { 'WARN' }) "state $($wd.State), last result $($wdi.LastTaskResult), last run $($wdi.LastRunTime) (it runs every 10 minutes; recheck after one cycle if WARN)"
$hb = Join-Path $script:DataRoot 'run\heartbeat'
if (Test-Path $hb) { $age = ((Get-Date) - (Get-Item $hb).LastWriteTime).TotalSeconds; Add-Result $R 'heartbeat' $(if ($age -lt 180) { 'PASS' } else { 'FAIL' }) "heartbeat age $([int]$age) s" }
$ver = (& $script:Aam version 2>&1 | Out-String).Trim()
Add-Result $R 'aam_version' $(if ($ver -eq [string]$s.aam_version) { 'PASS' } else { 'WARN' }) $ver

# doctor as SYSTEM (the service's account). doctor_as_system.ps1 (tools/trial) re-registers the one-shot task AAMTrialDoctor.
$ds = Join-Path $PSScriptRoot 'doctor_as_system.ps1'
if (Test-Path $ds) {
    $o = (& $ds 2>&1 | Out-String)
    # doctor_as_system.ps1 stops waiting after 60 s; on a busy box (first hour of a DC) the task still runs. Wait for it, then read the whole output file.
    $t0 = Get-Date; while ((Get-ScheduledTask AAMTrialDoctor).State -ne 'Ready' -and ((Get-Date) - $t0).TotalMinutes -lt 5) { Start-Sleep -Seconds 3 }
    if ($o -match 'output:\s*(\S+\.txt)' -and (Test-Path $Matches[1])) { $o = Get-Content -LiteralPath $Matches[1] -Raw }
    Set-Content -LiteralPath (Join-Path $script:EvidDir 'doctor_system.txt') -Value $o -Encoding UTF8
    $fails = @((Get-UpgDoctorFails $o) | ForEach-Object { $_ })   # the helper returns ,$names (one nested array): flatten it
    Add-Result $R 'doctor_system' $(if ($fails.Count -eq 0) { 'PASS' } else { 'FAIL' }) $(if ($fails.Count -eq 0) { 'no FAIL line (WARN lines are in doctor_system.txt; expected: certificate SAN until 07 has run)' } else { ($fails -join ' | ') })
    $dcLine = @($o -split "`r?`n" | Where-Object { $_ -match '(?i)domain|sysvol|time' }) -join ' | '
    Add-Result $R 'doctor_dc_rows' 'INFO' $dcLine
} else { Add-Result $R 'doctor_system' 'FAIL' 'doctor_as_system.ps1 is not next to this script' }
$dh = (& $script:Aam doctor 2>&1 | Out-String)
Set-Content -LiteralPath (Join-Path $script:EvidDir 'doctor_admin.txt') -Value $dh -Encoding UTF8
$st = (& $script:Aam status 2>&1 | Out-String)
Set-Content -LiteralPath (Join-Path $script:EvidDir 'status_after.txt') -Value $st -Encoding UTF8
Add-Result $R 'status' 'INFO' (($st -split "`r?`n" | Where-Object { $_.Trim() } | Select-Object -First 12) -join ' | ')

# aam check: one line per check, tab separated: id, state, message, fix. The mail group sends a test email.
$chk = (& $script:Aam check --only 'mail,nas,gcs' 2>&1 | Out-String)
Set-Content -LiteralPath (Join-Path $script:EvidDir 'aam_check.txt') -Value $chk -Encoding UTF8
foreach ($l in @($chk -split "`r?`n" | Where-Object { $_.Trim() })) {
    $f = $l -split "`t"
    if ($f.Count -ge 3) { Add-Result $R ('check_' + $f[0]) $(if ($f[1] -in 'PASS', 'NOT_TESTED') { $f[1] } elseif ($f[1] -eq 'WARN') { 'WARN' } else { 'FAIL' }) $f[2] }
}
if ($chk -notmatch 'PASS') { Add-Result $R 'aam_check' 'FAIL' 'aam check printed no PASS line' }

# certificate and dashboard
$tc = Join-Path $script:DataRoot 'tls\server.crt'
$x = New-Object Security.Cryptography.X509Certificates.X509Certificate2($tc)
$san = (($x.Extensions | Where-Object { $_.Oid.Value -eq '2.5.29.17' } | ForEach-Object { $_.Format($true) }) -join ' ') -replace '\s+', ' '
Add-Result $R 'cert_san_has_fqdn' $(if ($san -match [regex]::Escape($fqdn)) { 'PASS' } else { 'WARN' }) "SAN: $san (WARN = run 07_remake_cert.ps1)"
$tn = Test-NetConnection -ComputerName $fqdn -Port 8443 -WarningAction SilentlyContinue
Add-Result $R 'dashboard_port_fqdn' $(if ($tn.TcpTestSucceeded) { 'PASS' } else { 'FAIL' }) "$fqdn`:8443 reachable=$($tn.TcpTestSucceeded)"
try { $ip4 = (Resolve-DnsName $fqdn -Type A -ErrorAction Stop | Select-Object -First 1).IPAddress; Add-Result $R 'fqdn_resolves' 'PASS' "$fqdn -> $ip4" } catch { Add-Result $R 'fqdn_resolves' 'FAIL' $_.Exception.Message }
# Windows PowerShell 5.1 on Server 2016 cannot TLS-handshake the dashboard; the browser check is from the dev PC (see the plan).

if ($RunBackups) {
    if (-not (Get-Command Invoke-AamRun -ErrorAction SilentlyContinue)) { Add-Result $R 'run_backups' 'FAIL' 'ft_lib.ps1 (Invoke-AamRun) is not next to this script' }
    else {
        foreach ($t in @('nas', 'cloud')) {
            Assert-Quiet
            $res = Invoke-AamRun -Target $t -Tag ("dc_" + $t) -MaxMinutes $RunMaxMinutes
            $ok = ($res.Row -and $res.Row.status -eq 'SUCCESS')
            Add-Result $R "run_$t" $(if ($ok) { 'PASS' } else { 'FAIL' }) $(if ($res.Row) { "run $($res.RowId) $($res.Row.status) $($res.Row.status_reason) in $($res.RunSeconds) s" } else { "no row: exit $($res.Exit) $($res.Out)" })
        }
    }
} else { Add-Result $R 'run_backups' 'INFO' 'not run (add -RunBackups for the NAS and cloud Run Backup Now)' }
$R | Export-Csv -LiteralPath (Join-Path $script:EvidDir 'post_checks.csv') -NoTypeInformation -Encoding UTF8
$f = @($R | Where-Object { $_.State -eq 'FAIL' })
if ($f.Count -gt 0) { Write-DcLog ('POST-CHECKS: ' + $f.Count + ' FAIL: ' + (($f | ForEach-Object { $_.Id }) -join ', ')); exit 1 }
Write-DcLog 'POST-CHECKS OK'
exit 0
