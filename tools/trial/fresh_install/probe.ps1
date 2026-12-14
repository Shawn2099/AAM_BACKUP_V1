# Probe: start the installer in session 1, dump the window tree of the first page, screenshot, leave it open.
. 'C:\v2trial_stage\fresh_install\fi_lib.ps1'
$out = 'C:\v2trial_stage\probe'; New-Item -ItemType Directory -Force $out | Out-Null
Remove-Item "$out\tree.txt" -ErrorAction SilentlyContinue
if (-not (Get-SetupTops)) { Start-Process 'C:\v2trial_stage\AAMBackupSetup-2.1.1.exe'; Start-Sleep 10 }
Dump-Tree "$out\tree.txt"
$main = @(Get-SetupTops | ? { $_.Cls -eq 'TWizardForm' })
if ($main.Count) { Save-Shot "$out\p1.png" $main }
