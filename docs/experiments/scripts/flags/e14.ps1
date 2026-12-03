# E14 (NAS half): change only the mtime of 1,000 same-content files (2 MB each), sync to the share.
. C:\aam_lab\scripts\flags_lib.ps1
$src='E:\aam_lab\e14\src'; Reset-Dir 'E:\aam_lab\e14'; Reset-Dir 'F:\aam_lab\e14'; $root="$Share\e14\d"
for($i=0;$i -lt 1000;$i++){ Blob "$src\f$($i.ToString('0000')).bin" 0 1 }
for($i=0;$i -lt 1000;$i++){ $r=New-Object Random($i); $b=New-Object byte[] 2097152; $r.NextBytes($b); [IO.File]::WriteAllBytes("$src\f$($i.ToString('0000')).bin",$b) }
$log='C:\aam_lab\out\log\e14_first.jsonl'
$r=Run-RcIO $log (NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\run1"); "first backup exit=$($r.exit) secs=$($r.secs) readMB=$($r.readMB) writeMB=$($r.writeMB)"
$r=Run-RcIO $log (NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\run1b"); "idle rerun exit=$($r.exit) secs=$($r.secs) readMB=$($r.readMB) writeMB=$($r.writeMB)  $(Fmt-Counts (Sum-Log $log))"
foreach($step in @(@('later',3600),@('earlier',-7200))){
  $md5before=(Get-FileHash "$src\f0007.bin" -Algorithm MD5).Hash
  foreach($f in Get-ChildItem $src -File){ $f.LastWriteTime=$f.LastWriteTime.AddSeconds($step[1]) }
  $tag=$step[0]; $log="C:\aam_lab\out\log\e14_$tag.jsonl"
  $r=Run-RcIO $log (NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\mt_$tag"); $s=Sum-Log $log
  $ver=@(Lsf "$root\_versions\mt_$tag" 'p').Count
  $upd=@([IO.File]::ReadLines($log)|?{ $_ -match 'Updated modification time|modification time' }|select -first 1)
  "=== mtime changed $tag ($($step[1]) s) exit=$($r.exit) secs=$($r.secs) processReadMB=$($r.readMB) processWriteMB=$($r.writeMB)  $(Fmt-Counts $s)  files in _versions=$ver"
  "  sample msg: $(if($upd){($upd[0] -replace '^.*"msg":"','').Substring(0,80)})"
  $dm=(Get-Item "F:\aam_lab\e14\d\FY26-27\f0007.bin").LastWriteTime; $sm=(Get-Item "$src\f0007.bin").LastWriteTime; "  f0007 mtime src=$sm dst=$dm equal=$($dm -eq $sm)"
  $log2="C:\aam_lab\out\log\e14_${tag}_idle.jsonl"; $r2=Run-RcIO $log2 (NasArgs $src "$root\FY26-27" $log2 -bk "$root\_versions\mt_${tag}_2"); "  idle after: exit=$($r2.exit) secs=$($r2.secs) readMB=$($r2.readMB) writeMB=$($r2.writeMB)  $(Fmt-Counts (Sum-Log $log2))"
}
"ALL DONE"
