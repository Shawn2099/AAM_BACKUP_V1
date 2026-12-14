# Run 2, step 1: clean the failed attempt (uninstaller, move ProgramData aside, record leftovers).
$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim()
$log = "$ev\clean_failed_attempt.txt"
function L($m) { $m | Tee-Object -FilePath $log -Append }
L "before uninstall, program folder:"; Get-ChildItem 'C:\Program Files\AAM Backup' -Force -Recurse | % { L ("  " + $_.FullName.Replace('C:\Program Files\AAM Backup\','')) }
$p = Start-Process 'C:\Program Files\AAM Backup\unins000.exe' -ArgumentList '/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',"/LOG=$ev\failed_2.1.1\uninstall.log" -PassThru -Wait
L "uninstaller exit: $($p.ExitCode)"
Start-Sleep 4
L "after uninstall, program folder exists: $(Test-Path 'C:\Program Files\AAM Backup')"
if (Test-Path 'C:\Program Files\AAM Backup') { Get-ChildItem 'C:\Program Files\AAM Backup' -Force -Recurse | % { L ("  left: " + $_.FullName.Replace('C:\Program Files\AAM Backup\','')) } }
Move-Item 'C:\ProgramData\AAM' "$ev\failed_2.1.1_programdata" -ErrorAction Stop
L "ProgramData\AAM moved: exists now $(Test-Path 'C:\ProgramData\AAM')"
