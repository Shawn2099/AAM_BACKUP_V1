# B1: creation methods, contexts, privileges. param who = label only.
param($who='admin')
. C:\aam_lab\scripts\b_lib.ps1
"identity=$([Security.Principal.WindowsIdentity]::GetCurrent().Name) label=$who"
if($who -eq 'localservice'){
  try{ $r=([wmiclass]'root\cimv2:Win32_ShadowCopy').Create('E:\','ClientAccessible'); "WMI create ReturnValue=$($r.ReturnValue) id=$($r.ShadowID)" }catch{ "WMI create threw: $($_.Exception.Message)" }
  vssadmin create shadow /for=E: ; "vssadmin exit=$LASTEXITCODE"
  return
}
"BEFORE"; Show-Vss
$s=New-Snap; "WMI create rv=$($s.rv) ms=$($s.ms) dev=$($s.dev)"
Get-WmiObject Win32_ShadowCopy -Filter "ID='$($s.id)'" | Format-List ID,VolumeName,DeviceObject,Persistent,NoAutoRelease,ClientAccessible,NoWriters,InstallDate | Out-String
"WITH SNAPSHOT"; Show-Vss
Remove-Snap $s.id
"AFTER DELETE"; Show-Vss
$o=vssadmin create shadow /for=E: ; "vssadmin create exit=$LASTEXITCODE"; $o
$m=[regex]::Match(($o -join "`n"),'Shadow Copy ID: (\{[^}]+\})')
if($m.Success){ $id=$m.Groups[1].Value.ToUpper(); Add-Content $ledger "$id E: vssadmin"; vssadmin delete shadows /shadow=$id /quiet; "vssadmin delete exit=$LASTEXITCODE" }
foreach($ctx in 'Backup','FileShareRollback','AppRollback','ClientAccessibleWriters','NASRollback'){
  $r=([wmiclass]'root\cimv2:Win32_ShadowCopy').Create('E:\',$ctx); "WMI context $ctx ReturnValue=$($r.ReturnValue)"
  if($r.ReturnValue -eq 0){ Add-Content $ledger "$($r.ShadowID) E: $ctx"; Remove-Snap $r.ShadowID }
}
"END"; Show-Vss
