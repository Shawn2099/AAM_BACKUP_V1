# 09_observe_product.ps1 - READ-ONLY snapshot of the product and its tasks (P296: observe, do not adapt).
# Service state and start time, the trial tasks (account, last result, next run), the Watchdog task, the last
# lifecycle and crash log lines, the AamBackup and Service Control Manager events, the boot time. Output goes to the
# screen and to C:\aam_trial_evidence\dc_promotion_<date>\observe_<label>.txt. Changes nothing.
param([string]$Label = 'now')
. (Join-Path $PSScriptRoot 'dc_lib.ps1')
Initialize-DcRun ('09_observe_' + $Label)
$out = New-Object System.Collections.ArrayList
function Out-Line([string]$t) { [void]$out.Add($t); Write-Host $t }
Out-Line ("== observe $Label at " + (Get-Date -Format 's'))
$os = Get-CimInstance Win32_OperatingSystem
Out-Line ("last boot: " + $os.LastBootUpTime + "; domain role " + (Get-CimInstance Win32_ComputerSystem).DomainRole + "; domain " + (Get-CimInstance Win32_ComputerSystem).Domain)
$w = Get-CimInstance Win32_Service -Filter "Name='AamBackup'"
$st = $null; try { $st = (Get-Process -Id $w.ProcessId -ErrorAction Stop).StartTime } catch { }
Out-Line ("service AamBackup: state=$($w.State) start=$($w.StartMode) account=$($w.StartName) pid=$($w.ProcessId) process start=$st")
foreach ($t in @(Get-ScheduledTask | Where-Object { $_.TaskName -like 'AAMTrial*' -or $_.TaskName -eq 'Watchdog' })) {
    $i = $t | Get-ScheduledTaskInfo
    Out-Line ("task {0}{1}: state={2} user={3} logon={4} last={5} result={6} next={7}" -f $t.TaskPath, $t.TaskName, $t.State, $t.Principal.UserId, $t.Principal.LogonType, $i.LastRunTime, $i.LastTaskResult, $i.NextRunTime)
}
Out-Line '== service control events (System log, last 6 h)'
Get-WinEvent -FilterHashtable @{ LogName = 'System'; ProviderName = 'Service Control Manager'; StartTime = (Get-Date).AddHours(-6) } -ErrorAction SilentlyContinue |
    Where-Object { $_.Message -match 'AAM|Aam' } | Select-Object -First 20 | ForEach-Object { Out-Line ("{0} id={1} {2}" -f $_.TimeCreated.ToString('s'), $_.Id, ($_.Message -replace '\s+', ' ')) }
Out-Line '== Application log, AamBackup source or Error level mentioning aam (last 6 h)'
Get-WinEvent -FilterHashtable @{ LogName = 'Application'; StartTime = (Get-Date).AddHours(-6) } -ErrorAction SilentlyContinue |
    Where-Object { $_.ProviderName -match 'Aam|AAM' -or ($_.LevelDisplayName -eq 'Error' -and $_.Message -match 'aam') } | Select-Object -First 30 |
    ForEach-Object { Out-Line ("{0} {1} {2} id={3} {4}" -f $_.TimeCreated.ToString('s'), $_.LevelDisplayName, $_.ProviderName, $_.Id, (($_.Message -replace '\s+', ' ').Substring(0, [Math]::Min(300, $_.Message.Length)))) }
Out-Line '== logs'
$logs = @(Get-ChildItem (Join-Path $script:DataRoot 'logs') -Recurse -File -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending | Select-Object -First 8)
foreach ($l in $logs) { Out-Line ("{0} {1} bytes {2}" -f $l.FullName, $l.Length, $l.LastWriteTime) }
foreach ($l in @($logs | Where-Object { $_.Name -match 'crash|lifecycle|service' })) {
    Out-Line ("-- tail of " + $l.FullName)
    Get-Content -LiteralPath $l.FullName -Tail 25 -ErrorAction SilentlyContinue | ForEach-Object { Out-Line $_ }
}
Out-Line '== aam status'
(& $script:Aam status 2>&1 | Out-String) -split "`r?`n" | ForEach-Object { Out-Line $_ }
$out | Set-Content -LiteralPath (Join-Path $script:EvidDir ("observe_$Label.txt")) -Encoding UTF8
