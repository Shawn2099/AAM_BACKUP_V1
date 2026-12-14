# Install report, setup log (head), doctor, status. Run ON THE BOX. No secrets are printed by these programs (P150).
$ErrorActionPreference = 'Continue'
"== install report"; Get-Content (Get-ChildItem C:\ProgramData\AAM\install-report-*.txt | Sort LastWriteTime | Select -Last 1).FullName
"== setup log (key lines)"; Get-Content C:\v2trial\setup.log | Select-String -Pattern 'ANSWERS|exit|Exit|aam.exe|Running|Starting|install|Install' | Select -First 40 | % { $_.Line }
"== aam status"; & 'C:\Program Files\AAM Backup\aam.exe' status; "exit $LASTEXITCODE"
"== aam doctor"; & 'C:\Program Files\AAM Backup\aam.exe' doctor; "exit $LASTEXITCODE"
