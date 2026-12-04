# P250 (owner, 2026-12-04): after the running launcher exits (it finishes audit_nas, then defers by its old limits),
# swap in the launcher/sampler with -NoLimits support (old files kept as *.bak_p250), stop the old sampler (it would
# end at 22:05), and start the launcher as SYSTEM with -NoLimits -Priority BelowNormal. Run ON THE BOX, detached.
param([int]$WaitPid, [string]$Kit = 'C:\aam_labkit_SCALE', [string]$Root = 'E:\aam_scale')
$ErrorActionPreference = 'Stop'
$status = Join-Path $Root 'launcher\status.txt'
function Status([string]$m) { Add-Content -Path $status -Value "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) (p250 chain) $m" -Encoding UTF8 }
Status "waiting for launcher pid $WaitPid to exit"
while (Get-CimInstance Win32_Process -Filter "ProcessId=$WaitPid" -ErrorAction SilentlyContinue) { Start-Sleep -Seconds 20 }
Status "launcher pid $WaitPid has exited"
foreach ($f in 'scale_launcher.ps1', 'scale_sampler.ps1') {
    $new = Join-Path $Kit "p250_$f"
    Copy-Item (Join-Path $Kit $f) (Join-Path $Kit "$f.bak_p250") -Force
    Copy-Item $new (Join-Path $Kit $f) -Force
}
$sp = Get-Content (Join-Path $Root 'launcher\sampler.pid') -ErrorAction SilentlyContinue | Select-Object -First 1
if ($sp -and (Get-CimInstance Win32_Process -Filter "ProcessId=$sp" | Where-Object CommandLine -like '*scale_sampler*')) {
    Stop-Process -Id $sp -Force; Status "old sampler pid $sp stopped (it had StopAt 22:05); a new one starts with the launcher"
}
$stop = Join-Path $Root 'stop.request'
if (Test-Path $stop) { Status 'stop.request exists: not starting the launcher'; exit 2 }
$o = & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Kit 'scale_start.ps1') -Kit $Kit -Name SCALE -LauncherArgs '-NoLimits -Priority BelowNormal' 2>&1
Status "start: $($o -join ' ')"
