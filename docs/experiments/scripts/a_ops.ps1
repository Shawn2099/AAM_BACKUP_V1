# A0: what another process can do to a held / denied file.
. C:\aam_lab\scripts\lib.ps1
$ops='read','readShared','copy','rename','move','delete','write','renfolder'
$list=if($args){$args[0] -split '\+'}else{'none','excl','shareR','shareRW','shareRWD','range','rangeNoDel','mmap','mmapClosed','denyRead','denyAll'}
foreach($h in $list){
  $row="$h :"
  foreach($op in $ops){
    $d="E:\aam_lab\ops\$h-$op"; Reset-Dir $d; $p="$d\in\held.txt"; Put $p 'content of the held file'
    $rel=Hold $h $p
    $r=powershell -NoProfile -ExecutionPolicy Bypass -File C:\aam_lab\scripts\probe.ps1 $op $p
    try{ & $rel }catch{}
    $after=if(Test-Path $p){''}else{' (gone from path after release)'}
    "$h | $op | $r$after"
  }
}
