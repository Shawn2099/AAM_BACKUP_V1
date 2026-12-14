# Step 2: stop the service, copy all old data to the evidence folder, compare counts.
$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim()
$st = & 'C:\Program Files\AAM Backup\aam.exe' status | Out-String
if ($st -match 'running now|in progress|RUNNING') { "ACTIVE RUN? $st"; exit 2 }
if (Get-Process rclone -ErrorAction SilentlyContinue) { 'rclone running'; exit 2 }
Stop-Service AamBackup -ErrorAction Stop
(Get-Service AamBackup).Status
Start-Sleep 3
New-Item -ItemType Directory -Force "$ev\old_install\ProgramData_AAM","$ev\old_install\ProgramFiles_AAM_Backup" | Out-Null
robocopy 'C:\ProgramData\AAM' "$ev\old_install\ProgramData_AAM" /E /COPY:DAT /R:1 /W:1 /NFL /NDL /NP /LOG:"$ev\old_install\robocopy_programdata.log" | Out-Null
"rc programdata: $LASTEXITCODE"
robocopy 'C:\Program Files\AAM Backup' "$ev\old_install\ProgramFiles_AAM_Backup" /E /COPY:DAT /R:1 /W:1 /NFL /NDL /NP /LOG:"$ev\old_install\robocopy_programfiles.log" | Out-Null
"rc programfiles: $LASTEXITCODE"
foreach ($p in @(@('C:\ProgramData\AAM',"$ev\old_install\ProgramData_AAM"),@('C:\Program Files\AAM Backup',"$ev\old_install\ProgramFiles_AAM_Backup"))) {
  $a = @(Get-ChildItem $p[0] -Recurse -Force -File -ErrorAction SilentlyContinue)
  $b = @(Get-ChildItem $p[1] -Recurse -Force -File -ErrorAction SilentlyContinue)
  "{0}: {1} files / {2} bytes ; copy {3} files / {4} bytes" -f $p[0],$a.Count,($a|Measure Length -Sum).Sum,$b.Count,($b|Measure Length -Sum).Sum
}
Get-ChildItem 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall','HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall' | ? { $_.PSChildName -like '*AAM*' } | % { $_.PSChildName; (Get-ItemProperty $_.PSPath).UninstallString }
Get-ChildItem "$ev\old_install" -Recurse -Filter config.toml | % FullName
