<#
Run the compiled Go live-box lane test binary on the trial box, DETACHED (survives the ssh session), under C:\AAMLivebox only.
Never touches C:\AAMBackup. Copy to C:\AAMLivebox\box_run.ps1 and call it as a file.

  start : -Action start -Name s14 -Exe C:\AAMLivebox\livebox.test.exe -RunArgs "-lb.lane s14 -lb.stamp x1 -lb.days 14 -lb.prod-roots C:\AAMBackup,C:\ProgramData\AAM ..."
  status: -Action status -Name s14 [-Lane s14 -Stamp x1]   state, exit code, output tail, state.json of the lane
  stop  : -Action stop -Name s14                            kills the run and its child rclone.exe of the lane (lane-root command lines only)
  pull  : -Action pull -Name s14 -Stamp x1 -Lane s14 -Dest C:\AAMLivebox\pull   copies <stamp>\<lane>\ev (evidence) to Dest
Files in C:\AAMLivebox: <Name>_out.txt, <Name>_err.txt, <Name>_exit.txt, <Name>.pid, <Name>_run.ps1
#>
param(
    [Parameter(Mandatory = $true)][ValidateSet("start", "status", "stop", "pull")][string]$Action,
    [Parameter(Mandatory = $true)][ValidatePattern('^[A-Za-z0-9_-]+$')][string]$Name,
    [string]$RunArgs = "",
    [string]$Exe = "C:\AAMLivebox\livebox.test.exe",
    [string]$Lane = "",
    [string]$Stamp = "",
    [string]$Dest = "",
    [string]$Root = "C:\AAMLivebox",
    [int]$Tail = 15
)
$ErrorActionPreference = "Stop"
if (-not $Root.StartsWith("C:\AAMLivebox", [StringComparison]::OrdinalIgnoreCase)) { throw "Root must be under C:\AAMLivebox" }
$out = Join-Path $Root "${Name}_out.txt"
$err = Join-Path $Root "${Name}_err.txt"
$exitf = Join-Path $Root "${Name}_exit.txt"
$pidf = Join-Path $Root "${Name}.pid"
$runner = Join-Path $Root "${Name}_run.ps1"

function Get-RunPid { if (Test-Path $pidf) { [int](Get-Content $pidf -TotalCount 1) } else { $null } }

if ($Action -eq "start") {
    $old = Get-RunPid
    if ($old -and -not (Test-Path $exitf) -and (Get-Process -Id $old -ErrorAction SilentlyContinue)) { throw "run '$Name' is already running (pid $old)" }
    if (-not (Test-Path $Exe)) { throw "test binary not found: $Exe" }
    Remove-Item $out, $err, $exitf, $pidf -ErrorAction SilentlyContinue
    $argList = "-test.run ^TestLiveboxLane`$ -test.timeout 0 -test.v $RunArgs"
    $body = @(
        '$ErrorActionPreference = "Continue"',
        "Set-Location '$Root'",
        "`$p = Start-Process -FilePath '$Exe' -ArgumentList '$argList' -NoNewWindow -Wait -PassThru -RedirectStandardOutput '$out' -RedirectStandardError '$err'",
        "`$p.ExitCode | Set-Content -Path '$exitf'"
    )
    Set-Content -Path $runner -Value $body -Encoding ASCII
    $cmd = "powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"$runner`""
    $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = $Root }
    if ($r.ReturnValue -ne 0) { throw "Win32_Process.Create failed, code $($r.ReturnValue)" }
    Set-Content -Path $pidf -Value $r.ProcessId
    "started '$Name' pid $($r.ProcessId); check with: -Action status -Name $Name"
    return
}

if ($Action -eq "stop") {
    $p = Get-RunPid
    if (-not $p) { "no pid file for '$Name'"; return }
    # the test exe is a child of the run script; kill children first (test exe), then the script, then lane rclone only
    $kids = Get-CimInstance Win32_Process | Where-Object { $_.ParentProcessId -eq $p }
    foreach ($k in $kids) { Stop-Process -Id $k.ProcessId -Force -ErrorAction SilentlyContinue; "stopped child $($k.Name) $($k.ProcessId)" }
    Stop-Process -Id $p -Force -ErrorAction SilentlyContinue
    Get-CimInstance Win32_Process -Filter "Name='rclone.exe'" | Where-Object { $_.CommandLine -and $_.CommandLine -like "*$Root*" } |
        ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue; "stopped lane rclone $($_.ProcessId)" }
    "stopped '$Name'"
    return
}

if ($Action -eq "pull") {
    if (-not $Stamp -or -not $Lane -or -not $Dest) { throw "pull needs -Stamp -Lane -Dest" }
    $ev = Join-Path $Root "$Stamp\$Lane\ev"
    if (-not (Test-Path $ev)) { throw "no evidence folder $ev" }
    New-Item -ItemType Directory -Force -Path $Dest | Out-Null
    Copy-Item -Path (Join-Path $ev "*") -Destination $Dest -Recurse -Force
    "copied $ev to $Dest"
    return
}

# status
$state = "not started (no pid file)"
$procId = Get-RunPid
if ($procId) {
    if (Test-Path $exitf) { $state = "finished" }
    elseif (Get-Process -Id $procId -ErrorAction SilentlyContinue) { $state = "running" }
    else { $state = "DIED (process gone, no exit file)" }
}
"state: $state   pid: $procId"
if (Test-Path $exitf) { "exit code: $((Get-Content $exitf -TotalCount 1))" }
foreach ($f in @($out, $err)) {
    if (Test-Path $f) { "--- last $Tail lines of $(Split-Path $f -Leaf) ---"; Get-Content $f -Tail $Tail }
}
$cand = Get-ChildItem -Path (Join-Path $Root "*\*\ev\state.json") -ErrorAction SilentlyContinue |
    Where-Object { ((-not $Lane) -or ($_.Directory.Parent.Name -eq $Lane)) -and ((-not $Stamp) -or ($_.Directory.Parent.Parent.Name -eq $Stamp)) } |
    Sort-Object LastWriteTime -Descending | Select-Object -First 1
if ($cand) { "--- state.json ($($cand.FullName), updated $($cand.LastWriteTime)) ---"; Get-Content $cand.FullName -Raw | Select-Object -First 1 | ForEach-Object { $_.Substring(0, [Math]::Min(600, $_.Length)) } }
else { "no state.json yet" }
