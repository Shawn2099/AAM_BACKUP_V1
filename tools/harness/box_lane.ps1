# Starts one chunk of a harness lane on the trial box, detached with Win32_Process.Create so it survives the
# ssh session (Start-Process inside ssh is killed when ssh ends). Run ON THE BOX, elevated, for example via
# tools/harness/box_ps.sh after replacing the parameters, or:
#   powershell -File C:\aam_labkit\box_lane.ps1 -Scenario L00c_demo_cut.toml -UntilDay 1            (first chunk)
#   powershell -File C:\aam_labkit\box_lane.ps1 -Scenario L00c_demo_cut.toml -UntilDay 2 -Resume    (next chunks)
# Output goes to <Kit>\<lane>_run.log (append); aamsim's own log is in the lane's results folder.
# It never touches C:\AAMBackup* or the AamBackup services: the lane uses its own lab names and roots.
param(
    [string]$Kit = 'C:\aam_labkit',
    [Parameter(Mandatory)] [string]$Scenario,
    [int]$UntilDay = 0,
    [switch]$Resume
)
$ErrorActionPreference = 'Stop'
$sc = Join-Path $Kit $Scenario
$lane = [IO.Path]::GetFileNameWithoutExtension($Scenario)
$log = Join-Path $Kit "${lane}_run.log"
$runArgs = "run --aam `"$Kit\aam.exe`" --rclone `"$Kit\rclone.exe`""
if ($UntilDay -gt 0) { $runArgs += " --until-day $UntilDay" }
if ($Resume) { $runArgs += ' --resume' }
$cmd = "cmd.exe /c `"`"$Kit\aamsim.exe`" $runArgs `"$sc`" >> `"$log`" 2>&1`""
$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = $Kit }
if ($r.ReturnValue -ne 0) { throw "Win32_Process.Create failed, code $($r.ReturnValue)" }
"started pid $($r.ProcessId): $cmd"
