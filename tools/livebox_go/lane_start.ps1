<#
Start one live-box lane test binary DETACHED (survives the shell) and print where its evidence goes.
PS 5.1 safe. Never touches C:\AAMBackup. The lane writes everything under <LaneRoot>\<stamp>\<lane>\ev
(run.json at start, days.jsonl, snapshots.jsonl, manifests\, timings.jsonl, summary.json at the end).
Output of the process: <OutDir>\<Name>_out.txt, _err.txt, _exit.txt (exit code), .pid

  .\lane_start.ps1 -Name snapsmoke -Exe C:\x\lbsnap.test.exe -OutDir C:\AAMLivebox -RunArgs "-lb.lane fy -lb.stamp snapsmoke -lb.mode=fy ..."
#>
param(
    [Parameter(Mandatory = $true)][ValidatePattern('^[A-Za-z0-9_-]+$')][string]$Name,
    [Parameter(Mandatory = $true)][string]$Exe,
    [Parameter(Mandatory = $true)][string]$RunArgs,
    [string]$OutDir = "C:\AAMLivebox",
    [string]$LaneRoot = "C:\AAMLivebox"
)
$ErrorActionPreference = "Stop"
if (-not (Test-Path $Exe)) { throw "test binary not found: $Exe" }
if (-not (Test-Path $OutDir)) { New-Item -ItemType Directory -Path $OutDir | Out-Null }
$out = Join-Path $OutDir "${Name}_out.txt"
$err = Join-Path $OutDir "${Name}_err.txt"
$exitf = Join-Path $OutDir "${Name}_exit.txt"
$pidf = Join-Path $OutDir "${Name}.pid"
$runner = Join-Path $OutDir "${Name}_run.ps1"
if (Test-Path $pidf) {
    $old = [int](Get-Content $pidf -TotalCount 1)
    if (-not (Test-Path $exitf) -and (Get-Process -Id $old -ErrorAction SilentlyContinue)) { throw "run '$Name' is already running (pid $old)" }
}
Remove-Item $out, $err, $exitf, $pidf -ErrorAction SilentlyContinue
$argList = "-test.run ^TestLiveboxLane`$ -test.timeout 0 -test.v $RunArgs"
$body = @(
    '$ErrorActionPreference = "Continue"',
    "Set-Location '$OutDir'",
    "`$p = Start-Process -FilePath '$Exe' -ArgumentList '$argList' -NoNewWindow -Wait -PassThru -RedirectStandardOutput '$out' -RedirectStandardError '$err'",
    "`$p.ExitCode | Set-Content -Path '$exitf'"
)
Set-Content -Path $runner -Value $body -Encoding ASCII
$cmd = "powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"$runner`""
$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = $OutDir }
if ($r.ReturnValue -ne 0) { throw "Win32_Process.Create failed, code $($r.ReturnValue)" }
Set-Content -Path $pidf -Value $r.ProcessId
"started '$Name' pid $($r.ProcessId)"
"process output : $out (errors: $err, exit code when done: $exitf)"
$lane = ""; $stamp = ""; $root = $LaneRoot
if ($RunArgs -match '-lb\.lane[ =]+(\S+)') { $lane = $Matches[1] }
if ($RunArgs -match '-lb\.stamp[ =]+(\S+)') { $stamp = $Matches[1] }
if ($RunArgs -match '-lb\.root[ =]+(\S+)') { $root = $Matches[1] }
"lane evidence  : $root\$stamp\$lane\ev  (run.json, days.jsonl, snapshots.jsonl, manifests\, timings.jsonl, summary.json)"
