# t21_detached.ps1 - start one trial21 script detached, so it survives a closed ssh session or logoff (long steps:
# t08 Run/Propagate, t02 Restore, t04 Run, t05 Kill). Output goes to a log file next to the evidence.
#   t21_detached.ps1 -Script t08_cloud_timing.ps1 -ScriptArgs '-Action Run -Set set2 -Confirm'
#   Get-Content C:\aam_trial_evidence\t21_detached_<name>_<time>.log -Wait -Tail 30
# Only scripts named tNN*.ps1 in this folder can be started. Nothing is deleted.
param([Parameter(Mandatory)][string]$Script, [string]$ScriptArgs = '')
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if ($Script -notmatch '^t\d\d[a-z0-9_]*\.ps1$') { throw 'Only tNN*.ps1 scripts of this folder.' }
$path = Join-Path $PSScriptRoot $Script
if (-not (Test-Path $path)) { throw "Missing $path" }
New-Item -ItemType Directory -Force $T21.EvRoot | Out-Null
$log = Join-Path $T21.EvRoot ("t21_detached_{0}_{1}.log" -f [IO.Path]::GetFileNameWithoutExtension($Script), (Get-Date -Format 'yyyyMMdd_HHmmss'))
$cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "& ''' + $path + ''' ' + $ScriptArgs + ' *>> ''' + $log + '''"'
$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = $PSScriptRoot }
if ($r.ReturnValue -ne 0) { throw "Create failed: $($r.ReturnValue)" }
Write-Host "started, process id $($r.ProcessId)"
Write-Host "log: $log"
