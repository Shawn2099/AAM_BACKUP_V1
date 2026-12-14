$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim()
Move-Item 'C:\ProgramData\AAM' "$ev\old_programdata_moved" -ErrorAction Stop
"moved; exists now: " + (Test-Path 'C:\ProgramData\AAM')
(Get-ChildItem "$ev\old_programdata_moved" -Recurse -Force -File | Measure).Count
Get-Content C:\v2trial_stage\extract_secrets.ps1 | Select -First 30
