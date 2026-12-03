# E5 + E9: kill rclone hard during a 5 GB copy to the share; default multi-thread vs --multi-thread-streams 1.
. C:\aam_lab\scripts\flags_lib.ps1
$src='E:\aam_lab\e5\src'; Reset-Dir 'E:\aam_lab\e5'; Reset-Dir 'F:\aam_lab\e5'
"[$(Now)] building 5 GB files"
Blob "$src\big.bin" 5120 11; Blob "$src\other.bin" 5120 12; [IO.File]::WriteAllText("$src\small.txt",'s')
function Tree($phys){ if(Test-Path "$phys"){ Get-ChildItem $phys -Recurse -File -Force|sort FullName|%{ "    {0}  {1:N0} bytes" -f $_.FullName.Substring($phys.Length+1),$_.Length } } }
function Case($tag,[string[]]$extra,[bool]$oldCopy,[string]$killAtMB){
  $d="F:\aam_lab\e5\$tag"; $root="$Share\e5\$tag"; Reset-Dir $d; [IO.Directory]::CreateDirectory("$d\FY26-27")|Out-Null
  if($oldCopy){ Blob "$d\FY26-27\big.bin" 5120 99 }   # an older, different version of big.bin already in main
  "=== $tag  oldCopyInMain=$oldCopy extra=[$($extra -join ' ')] kill $killAtMB s after the .partial file appears  [$(Now)]"
  $log="C:\aam_lab\out\log\e5_${tag}_kill.jsonl"; Remove-Item $log -ea 0
  $a=NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\run1" -Extra $extra
  $a=$a|%{ if($_ -match '\s'){ '"'+$_+'"' } else { $_ } }
  $p=Start-Process $rc -ArgumentList ($a -join ' ') -PassThru -WindowStyle Hidden
  $t0=Get-Date; $killed=$false; $seen=$null
  while(-not $p.HasExited){ Start-Sleep -Milliseconds 300
    $pf=@(Get-ChildItem "$d\FY26-27" -Recurse -File -Force -ea 0|?{ $_.Name -like "*.partial" }); if($pf.Count -and -not $seen){ $seen=Get-Date }
    if($seen -and ((Get-Date)-$seen).TotalSeconds -gt [int]$killAtMB){ Stop-Process -Id $p.Id -Force; $killed=$true; break }
    if(((Get-Date)-$t0).TotalSeconds -gt 600){ Stop-Process -Id $p.Id -Force; break } }
  Start-Sleep 3
  "killed=$killed after $([int]((Get-Date)-$t0).TotalSeconds)s ; rclone running: $(@(Get-Process rclone -ea 0).Count)"
  "AFTER KILL main:"; Tree "$d\FY26-27"; "AFTER KILL versions:"; Tree "$d\_versions"
  # next sync with product flags
  $log2="C:\aam_lab\out\log\e5_${tag}_next.jsonl"
  $r=Run-Rc $log2 (NasArgs $src "$root\FY26-27" $log2 -bk "$root\_versions\run2" -Extra $extra); $s=Sum-Log $log2
  "NEXT SYNC exit=$($r.exit) secs=$($r.secs)  $(Fmt-Counts $s)"; $s.errors|%{"  ERR: $_"}
  Get-Content $log2 | %{ $_ } | ?{ $_ -match 'partial|Moved into backup dir' } | select -first 6 | %{ "  log: $($_.Substring(0,[math]::Min(260,$_.Length)))" }
  "AFTER NEXT main:"; Tree "$d\FY26-27"; "AFTER NEXT versions:"; Tree "$d\_versions"
  $qc=& $rc check $src "$root\FY26-27" --one-way --size-only --config C:\aam_lab\none.conf 2>&1|select -last 1; "quick check (--size-only) exit=$LASTEXITCODE $qc"
  $fc=& $rc check $src "$root\FY26-27" --config C:\aam_lab\none.conf --combined C:\aam_lab\out\e5_chk_$tag.txt 2>&1|select -last 2; "full check (two-way, hashes) exit=$LASTEXITCODE $($fc -join ' | ')"
  Get-Content C:\aam_lab\out\e5_chk_$tag.txt|?{$_ -notmatch '^='}|select -first 6|%{"    $_"}
}
Case 'mt_default_old' @() $true '8'
Case 'mt1_old' @('--multi-thread-streams','1') $true '8'
Case 'mt_default_new' @() $false '8'
Case 'mt1_new' @('--multi-thread-streams','1') $false '8'
# E9 complete runs, time only
foreach($v in @(@('default',@()),@('streams1',@('--multi-thread-streams','1')))){
  $d="F:\aam_lab\e5\full_$($v[0])"; Reset-Dir $d; $log="C:\aam_lab\out\log\e5_full_$($v[0]).jsonl"
  $r=Run-RcIO $log (NasArgs $src "$Share\e5\full_$($v[0])\FY26-27" $log -bk "$Share\e5\full_$($v[0])\_versions\run1" -Extra $v[1])
  $h1=(Get-FileHash $src\big.bin -Algorithm MD5).Hash; $h2=(Get-FileHash "$d\FY26-27\big.bin" -Algorithm MD5).Hash
  "=== E9 COMPLETE $($v[0]): exit=$($r.exit) secs=$($r.secs) readMB=$($r.readMB) writeMB=$($r.writeMB) md5 equal=$($h1 -eq $h2)  $(Fmt-Counts (Sum-Log $log))"
}
"ALL DONE"
