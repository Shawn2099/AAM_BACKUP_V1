# E16: exclusive in-place writer that grows the file and keeps the handle open. Live drive vs VSS snapshot, flush variants, byte-range holder.
. C:\aam_lab\scripts\flags_lib.ps1
$ledger='C:\aam_lab\out\my_shadows.txt'
function MD5b([byte[]]$b){ $m=[Security.Cryptography.MD5]::Create(); ([BitConverter]::ToString($m.ComputeHash($b))).Replace('-','') }
function FileMD5($p){ try{ MD5b ([IO.File]::ReadAllBytes($p)) }catch{ "unreadable" } }
$base='E:\aam_lab\e16'; Reset-Dir $base; Reset-Dir 'F:\aam_lab\e16'
function Which($h,$old,$s1,$s2){ if($h -eq $old){'OLD'}elseif($h -eq $s1){'STAGE1(up to flush point)'}elseif($h -eq $s2){'STAGE2(all written)'}else{'OTHER'} }
foreach($v in 'noflush','flush','flushdisk','range'){
  $src="$base\$v"; New-Item -ItemType Directory -Force $src|Out-Null; $f="$src\tally.dat"
  $r=New-Object Random(16); $old=New-Object byte[] 96256; $r.NextBytes($old); [IO.File]::WriteAllBytes($f,$old)
  $root1="$Share\e16\${v}_live"; $root2="$Share\e16\${v}_snap"
  foreach($rt in $root1,$root2){ $l="C:\aam_lab\out\log\e16_${v}_prime.jsonl"; [void](Run-Rc $l (NasArgs $src "$rt\FY26-27" $l -bk "$rt\_versions\p")) }
  Start-Sleep 2
  "=== E16 variant $v [$(Now)]  initial size=$((Get-Item $f).Length) mtime=$((Get-Item $f).LastWriteTime.ToString('HH:mm:ss.fff')) md5=$(MD5b $old)"
  $fshare=if($v -eq 'range'){'ReadWrite'}else{'None'}
  $fs=[IO.File]::Open($f,'Open','ReadWrite',$fshare)
  if($v -eq 'range'){ $fs.Lock(0,2000000) }
  $s1=[byte[]]$old.Clone(); $s1=New-Object byte[] 154624; [Array]::Copy($old,$s1,$old.Length)
  $r2=New-Object Random(17); $n1=New-Object byte[] 10240; $r2.NextBytes($n1); [Array]::Copy($n1,0,$s1,0,10240)
  $ext=New-Object byte[] (154624-96256); $r2.NextBytes($ext); [Array]::Copy($ext,0,$s1,96256,$ext.Length)
  Start-Sleep 3
  $fs.Position=0; $fs.Write($s1,0,$s1.Length)           # stage 1: overwrite first 10 KB (already in $s1) and extend to 151 KB
  if($v -eq 'flush' -or $v -eq 'range'){ $fs.Flush() } elseif($v -eq 'flushdisk'){ $fs.Flush($true) }
  $s2=[byte[]]$s1.Clone(); $n2=New-Object byte[] 8192; $r2.NextBytes($n2); [Array]::Copy($n2,0,$s2,20000,8192)
  Start-Sleep 2
  $fs.Position=20000; $fs.Write($n2,0,$n2.Length)       # stage 2, never flushed
  $h1=MD5b $s1; $h2=MD5b $s2; $ho=MD5b $old
  "  holder wrote: stage1 size=$($s1.Length) md5=$h1 ; stage2 (extra 8 KB unflushed) md5=$h2 ; handle.Length=$($fs.Length)"
  "  Get-Item while open: size=$((Get-Item $f).Length) mtime=$((Get-Item $f).LastWriteTime.ToString('HH:mm:ss.fff'))"
  "  dir: " + ((cmd /c "dir `"$f`"" | ?{ $_ -match 'tally' }) -join '')
  "  rclone lsf live: " + ((& $rc lsf $src --format pst --config C:\aam_lab\none.conf) -join ' ; ')
  # live sync
  $l="C:\aam_lab\out\log\e16_${v}_live.jsonl"; $r=Run-Rc $l (NasArgs $src "$root1\FY26-27" $l -bk "$root1\_versions\r1"); $s=Sum-Log $l
  $d="F:\aam_lab\e16\${v}_live\FY26-27\tally.dat"
  "  LIVE sync: exit=$($r.exit) $(Fmt-Counts $s) errors=[$($s.errors -join ' || ')]  dest size=$((Get-Item $d).Length) content=$(Which (FileMD5 $d) $ho $h1 $h2)"
  # snapshot while handle open
  $t=Get-Date; $sr=([wmiclass]'root\cimv2:Win32_ShadowCopy').Create('E:\','ClientAccessible'); $id=$sr.ShadowID
  if($sr.ReturnValue -ne 0){ "  snapshot create failed rv=$($sr.ReturnValue)" } else {
    Add-Content $ledger "$id E:\ $(Get-Date -Format o)"; $dev=(Get-WmiObject Win32_ShadowCopy -Filter "ID='$id'").DeviceObject
    $sp="$dev\aam_lab\e16\$v"
    "  snapshot $id created in $([int]((Get-Date)-$t).TotalMilliseconds) ms; device=$dev ; path=$sp"
    try{ $fi=New-Object IO.FileInfo "$sp\tally.dat"; "  snapshot file via .NET: size=$($fi.Length) mtime=$($fi.LastWriteTime.ToString('HH:mm:ss.fff')) md5=$(Which (FileMD5 "$sp\tally.dat") $ho $h1 $h2)" }catch{ "  .NET on snapshot failed: $($_.Exception.Message)" }
    "  rclone lsf snapshot: " + ((& $rc lsf $sp --format pst --config C:\aam_lab\none.conf) -join ' ; ')
    $l="C:\aam_lab\out\log\e16_${v}_snap.jsonl"; $r=Run-Rc $l (NasArgs $sp "$root2\FY26-27" $l -bk "$root2\_versions\r1"); $s=Sum-Log $l
    $d2="F:\aam_lab\e16\${v}_snap\FY26-27\tally.dat"
    "  SNAPSHOT sync: exit=$($r.exit) $(Fmt-Counts $s) errors=[$($s.errors -join ' || ')]  dest size=$((Get-Item $d2).Length) content=$(Which (FileMD5 $d2) $ho $h1 $h2)"
    $ck=& $rc check $sp "$root2\FY26-27" --config C:\aam_lab\none.conf 2>&1|select -last 1; "  check snapshot vs dest exit=$LASTEXITCODE $ck"
    $s0=Get-WmiObject Win32_ShadowCopy -Filter "ID='$id'"; $s0.Delete(); "  deleted snapshot $id; remaining shadows=$(@(Get-WmiObject Win32_ShadowCopy).Count)"
  }
  if($v -eq 'range'){ $fs.Unlock(0,2000000) }
  $fs.Close()
  "  after handle closed: size=$((Get-Item $f).Length) mtime=$((Get-Item $f).LastWriteTime.ToString('HH:mm:ss.fff')) md5=$(Which (FileMD5 $f) $ho $h1 $h2)"
  $l="C:\aam_lab\out\log\e16_${v}_live2.jsonl"; $r=Run-Rc $l (NasArgs $src "$root1\FY26-27" $l -bk "$root1\_versions\r2"); "  LIVE sync after close: exit=$($r.exit) $(Fmt-Counts (Sum-Log $l)) dest content=$(Which (FileMD5 $d) $ho $h1 $h2)"
}
"ALL DONE"
