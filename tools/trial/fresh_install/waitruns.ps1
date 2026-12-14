$aam='C:\Program Files\AAM Backup\aam.exe'
$sw=[Diagnostics.Stopwatch]::StartNew()
while ($sw.Elapsed.TotalMinutes -lt 8) {
  $s = & $aam status | Out-String
  if (($s -match 'last run: \S') -and ([regex]::Matches($s,'last run: none yet').Count -eq 0)) { break }
  Start-Sleep 15
}
Get-Date -Format 'HH:mm:ss'; $s
