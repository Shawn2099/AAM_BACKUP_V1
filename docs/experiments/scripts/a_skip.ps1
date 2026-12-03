# "Skip and carry on": run; on failure rerun ONCE excluding the files / unlistable folders named in rclone's JSON log.
. C:\aam_lab\scripts\lib.ps1
function Esc($s){ [regex]::Replace($s,'[\\*\?\[\]\{\}]',{ param($m) '\'+$m.Value }) }
function Excludes($log){
  $set=[ordered]@{}
  foreach($line in Get-Content $log -Encoding UTF8){ $j=$line|ConvertFrom-Json
    if($j.level -ne 'error' -or -not $j.object){continue}
    if($j.msg -match '^failed to open directory|^error reading source directory'){ $set['/'+(Esc $j.object)+'/**']=1 }
    elseif($j.msg -match '^Failed to copy|^Failed to calculate src hash'){ $set['/'+(Esc $j.object)]=1 } }
  @($set.Keys)
}
$ml=-join ([char[]](0x0D2E,0x0D32,0x0D2F,0x0D3E,0x0D33,0x0D02))
$held=@('work\plain held.txt','work\a[1].txt','work\b{x,y}.txt','work\c{{d}}.txt',"$ml\$ml [2].txt",'work\# ; (e)+^$.txt')
$decoy=@('work\a1.txt','work\bx.txt',"$ml\$ml 2.txt")
foreach($kind in 'local','smb'){
  $case="skip"; $src="E:\aam_lab\a\$kind-$case"; Reset-Dir $src; Reset-Dir (PhysFor $kind $case); $script:runNo=0; $root=RootFor $kind $case
  foreach($f in $held+$decoy+'work\range.dat','work\denied.txt','shut\inside.txt','shut\will_be_deleted.txt','other\plain.txt','other\removed.txt'){ Put "$src\$f" "v1" }
  "=== $kind skip-and-rerun"; Run-Nas $src $root "$kind-$case" | select -first 1
  foreach($f in $held+$decoy+'work\range.dat','work\denied.txt','shut\inside.txt','other\plain.txt'){ Put "$src\$f" "version two" }
  Remove-Item "$src\other\removed.txt","$src\shut\will_be_deleted.txt"
  $rel=@(); foreach($f in $held){ $rel+=Hold excl "$src\$f" }; $rel+=Hold range "$src\work\range.dat"; $rel+=Hold denyRead "$src\work\denied.txt"
  icacls "$src\shut" /deny '*S-1-1-0:(RD)' | Out-Null
  try{
    Run-Nas $src $root "$kind-$case" | select -first 1
    $ex=Excludes "C:\aam_lab\out\log\$kind-$case-$($script:runNo).jsonl"
    "  excludes taken from the log ($($ex.Count)):"; $ex|%{ "    $_" }
    $xf="C:\aam_lab\out\$kind-excludes.txt"; [IO.File]::WriteAllLines($xf,[string[]]$ex)
    Run-Nas $src $root "$kind-$case" @('--exclude-from',$xf)
    Show-Dest $kind $case
  } finally { $rel|%{ & $_ }; icacls "$src\shut" /remove:d '*S-1-1-0' | Out-Null }
  "  -- next night, released"; Run-Nas $src $root "$kind-$case" | select -first 1; Show-Dest $kind $case

  $case="ignerr"; $src="E:\aam_lab\a\$kind-$case"; Reset-Dir $src; Reset-Dir (PhysFor $kind $case); $script:runNo=0; $root=RootFor $kind $case
  Put "$src\shut\keep1.txt" 'k1'; Put "$src\shut\sub\keep2.txt" 'k2'; Put "$src\other\removed.txt" 'r'
  "=== $kind --ignore-errors with an unlistable folder"; Run-Nas $src $root "$kind-$case" | select -first 1
  Remove-Item "$src\other\removed.txt"
  icacls "$src\shut" /deny '*S-1-1-0:(RD)' | Out-Null
  try{ Run-Nas $src $root "$kind-$case" @('--ignore-errors'); Show-Dest $kind $case } finally { icacls "$src\shut" /remove:d '*S-1-1-0' | Out-Null }
}
