# VSS helpers. Every snapshot created is written to C:\aam_lab\out\my_shadows.txt and only those IDs are ever deleted.
$ledger='C:\aam_lab\out\my_shadows.txt'
function New-Snap($vol='E:\'){
  $t=Get-Date
  $r=([wmiclass]'root\cimv2:Win32_ShadowCopy').Create($vol,'ClientAccessible')
  $ms=[int]((Get-Date)-$t).TotalMilliseconds
  if($r.ReturnValue -ne 0){ return [pscustomobject]@{rv=$r.ReturnValue;id=$null;dev=$null;ms=$ms} }
  Add-Content $ledger "$($r.ShadowID) $vol $(Get-Date -Format o)"
  $s=Get-WmiObject Win32_ShadowCopy -Filter "ID='$($r.ShadowID)'"
  [pscustomobject]@{rv=0;id=$r.ShadowID;dev=$s.DeviceObject;ms=$ms}
}
function Remove-Snap($id){
  $t=Get-Date
  $s=Get-WmiObject Win32_ShadowCopy -Filter "ID='$id'"
  if(-not $s){ return "snapshot $id not present" }
  $s.Delete(); "deleted $id in $([int]((Get-Date)-$t).TotalMilliseconds) ms"
}
function Show-Vss(){
  "--- shadows: " + (@(Get-WmiObject Win32_ShadowCopy).Count)
  (vssadmin list shadowstorage | Select-Object -Skip 3 | Where-Object {$_.Trim()}) -join "`n"
}
