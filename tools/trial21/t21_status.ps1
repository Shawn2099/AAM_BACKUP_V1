# t21_status.ps1 - read the state of the newest (or a named) detached trial21 run. Read-only.
#   t21_status.ps1                 newest detached log: is it running, DONE ok / FAILED, last 40 lines
#   t21_status.ps1 -Name t08       newest log whose name contains t08
#   t21_status.ps1 -List           the 15 newest logs with their last line
param([string]$Name = '', [int]$Tail = 40, [switch]$List)
$ev = 'C:\aam_trial_evidence'
$logs = Get-ChildItem $ev -Filter 't21_detached_*.log' -ErrorAction SilentlyContinue | Where-Object { $_.Name -like "*$Name*" } | Sort-Object LastWriteTime -Descending
if (-not $logs) { Write-Host 'no detached logs'; return }
if ($List) { $logs | Select-Object -First 15 | ForEach-Object { '{0}  {1}  {2}' -f $_.LastWriteTime.ToString('s'), $_.Name, (Get-Content $_.FullName -Tail 1) }; return }
$l = $logs[0]
$first = Get-Content $l.FullName -TotalCount 1
$pidv = if ($first -match ' pid (\d+) ') { [int]$Matches[1] } else { 0 }
$alive = [bool](Get-Process -Id $pidv -ErrorAction SilentlyContinue)
$last = Get-Content $l.FullName -Tail 1
$state = if ($last -like 'T21-DONE ok*') { 'DONE ok' } elseif ($last -like 'T21-DONE FAILED*') { 'FAILED' } elseif ($alive) { 'RUNNING' } else { 'ENDED WITHOUT A DONE LINE (killed or box restarted)' }
Write-Host "log:   $($l.FullName)"; Write-Host "state: $state (pid $pidv)"; Write-Host '----'
Get-Content $l.FullName -Tail $Tail
