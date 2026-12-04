# Scale test resource sampler (started detached by scale_launcher.ps1). Every 15 s it appends to a CSV, for the
# lab program's processes only (aam.exe and rclone.exe whose path is under -Bin, and the scalegen python):
# cpu seconds so far, working set, private bytes, I/O read and write bytes; plus whole-machine CPU % and the
# physical disk's busy % and queue. Matching is by executable path or command line, never by name alone, so
# the real install's and the L20 lane's processes are not sampled. Stops when the launcher is gone and none of
# its processes is left, or at -StopAt box time.
param(
    [Parameter(Mandatory)] [string]$Bin,
    [Parameter(Mandatory)] [string]$Out,
    [int]$LauncherPid = 0,
    [string]$PidFile = '',
    [string]$StopAt = '22:05',
    [int]$Every = 15
)
$ErrorActionPreference = 'Continue'
if ($PidFile) { Set-Content -Path $PidFile -Value $PID -Encoding ASCII }
if (-not (Test-Path $Out)) {
    Add-Content -Path $Out -Value 'time,kind,pid,name,cpu_s,ws_mb,private_mb,read_mb,write_mb,machine_cpu_pct,disk_busy_pct,disk_queue' -Encoding ASCII
}
if ($StopAt -ne 'never') { $h, $m = $StopAt.Split(':'); $stopMin = [int]$h * 60 + [int]$m } else { $stopMin = 99999 }
$binLow = $Bin.ToLower()
$idle = 0
while ($true) {
    $now = Get-Date
    if ($now.Hour * 60 + $now.Minute -ge $stopMin) { break }
    $cpu = (Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'" -ErrorAction SilentlyContinue).PercentProcessorTime
    $disk = Get-CimInstance Win32_PerfFormattedData_PerfDisk_PhysicalDisk -Filter "Name='_Total'" -ErrorAction SilentlyContinue
    $ps = @(Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
            ($_.ExecutablePath -and $_.ExecutablePath.ToLower().StartsWith($binLow)) -or
            ($_.Name -eq 'python.exe' -and $_.CommandLine -like '*scalegen.py*') })
    $t = $now.ToString('yyyy-MM-dd HH:mm:ss')
    $lines = @("$t,machine,0,_,0,0,0,0,0,$cpu,$($disk.PercentDiskTime),$($disk.CurrentDiskQueueLength)")
    foreach ($p in $ps) {
        $cs = [math]::Round(($p.KernelModeTime + $p.UserModeTime) / 1e7, 1)
        $lines += "$t,proc,$($p.ProcessId),$($p.Name),$cs,$([math]::Round($p.WorkingSetSize/1MB,1)),$([math]::Round($p.PrivatePageCount/1MB,1)),$([math]::Round($p.ReadTransferCount/1MB,1)),$([math]::Round($p.WriteTransferCount/1MB,1)),,,"
    }
    Add-Content -Path $Out -Value $lines -Encoding ASCII
    $launcherAlive = $LauncherPid -gt 0 -and (Get-CimInstance Win32_Process -Filter "ProcessId=$LauncherPid" -ErrorAction SilentlyContinue)
    if (-not $launcherAlive -and $ps.Count -eq 0) { $idle++ } else { $idle = 0 }
    if ($idle -ge 4) { break }
    Start-Sleep -Seconds $Every
}
if ($PidFile) { Remove-Item $PidFile -Force -ErrorAction SilentlyContinue }
