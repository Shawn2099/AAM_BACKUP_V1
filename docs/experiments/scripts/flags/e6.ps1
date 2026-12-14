# E6: check and repair copy with --files-from-raw (50 files) in a 30,000-file destination (E1 base), with and without --no-traverse.
. C:\aam_lab\scripts\flags_lib.ps1
$src='E:\aam_lab\e1\src'; $dstP='F:\aam_lab\e1\base\FY26-27'; $root="$Share\e1\base"; $dst="$root\FY26-27"
# 50 files unchanged between day 1 and day 2 (idx%5 in 2..4, not deleted/renamed): from folders d010..d019
$list=@(); foreach($d in 10..19){ foreach($j in 0..99){ $i=$d*100+$j; if($i%5 -ge 2 -and $i%100 -ne 2 -and $i%300 -ne 3){ $list+="d$($d.ToString('000'))/f$($i.ToString('00000')).dat" } } }
$list=$list|select -first 50; [IO.File]::WriteAllLines('C:\aam_lab\out\e6_list.txt',$list)
# damage the destination: change 5 files (same size), delete 2
$list[0..4]|%{ $p="$dstP\$($_.Replace('/','\'))"; $b=[IO.File]::ReadAllBytes($p); $b[0]=($b[0]+1)%256; [IO.File]::WriteAllBytes($p,$b); (Get-Item $p).LastWriteTime=(Get-Item "$src\$($_.Replace('/','\'))").LastWriteTime }
$list[5..6]|%{ Remove-Item "$dstP\$($_.Replace('/','\'))" }
"destination files: $((Get-ChildItem $dstP -Recurse -File|measure).Count); list=50; damaged 5 (content), removed 2"
function CountDebug($log){ $n=0;$lst=0;$new=0; foreach($l in [IO.File]::ReadLines($log)){ if($l -match 'Waiting for checks|Waiting for transfers'){continue}; if($l -match '"msg":"[^"]*(list|List)'){$lst++}; if($l -match 'NewObject|newobject'){$new++} }; "debug lines with list=$lst" }
foreach($nt in $false,$true){
  $tag=if($nt){'notraverse'}else{'traverse'}
  "=== CHECK $tag [$(Now)]"
  $log="C:\aam_lab\out\log\e6_check_$tag.jsonl"; Remove-Item $log -ea 0
  $a=@('check',$src,$dst,'--one-way','--files-from-raw','C:\aam_lab\out\e6_list.txt','--combined',"C:\aam_lab\out\e6_chk_$tag.txt",'--use-json-log','--log-file',$log,'--log-level','INFO','--retries','1','--retries-sleep','5s','--skip-links','--ignore-case-sync','--checkers','4'); if($nt){$a+='--no-traverse'}
  $t=Get-Date; $ErrorActionPreference='Continue'; & $rc @a 2>&1|select -last 2|%{ "  out: $_" }; $x=$LASTEXITCODE; $ErrorActionPreference='Stop'
  "check exit=$x secs=$([math]::Round(((Get-Date)-$t).TotalSeconds,1))  combined: " + ((Get-Content C:\aam_lab\out\e6_chk_$tag.txt|%{$_.Substring(0,1)}|group|%{"$($_.Name)=$($_.Count)"}) -join ' ')
  # debug run to count listings
  $dlog="C:\aam_lab\out\log\e6_check_${tag}_dbg.txt"; $a2=$a|?{ $_ -notin '--use-json-log' }; $a2=@($a2|%{$_}); 
  $a3=@('check',$src,$dst,'--one-way','--files-from-raw','C:\aam_lab\out\e6_list.txt','--retries','1','-vv','--log-file',$dlog,'--skip-links','--ignore-case-sync','--checkers','4'); if($nt){$a3+='--no-traverse'}
  Remove-Item $dlog -ea 0; & $rc @a3 2>$null|Out-Null; "  -vv log lines=$((Get-Content $dlog|measure).Count); lines mentioning 'Listing'/'list'=$((Select-String -Path $dlog -Pattern 'ist(ing|ed)? ' -SimpleMatch:$false|measure).Count); NewObject-ish=$((Select-String -Path $dlog -Pattern 'newobject|NewObject|Statting|stat' -ea 0|measure).Count)"
  Select-String -Path $dlog -Pattern 'Waiting|Listing|Failed|dir' | select -first 5 | %{ "    dbg: $($_.Line.Substring(0,[math]::Min(200,$_.Line.Length)))" }
}
foreach($nt in $false,$true){
  $tag=if($nt){'notraverse'}else{'traverse'}
  "=== REPAIR COPY $tag [$(Now)]"
  # re-damage 5 content, remove 2 (they were repaired by the previous variant)
  $list[0..4]|%{ $p="$dstP\$($_.Replace('/','\'))"; $b=[IO.File]::ReadAllBytes($p); $b[0]=($b[0]+1)%256; [IO.File]::WriteAllBytes($p,$b); (Get-Item $p).LastWriteTime=(Get-Item "$src\$($_.Replace('/','\'))").LastWriteTime }
  $list[5..6]|%{ Remove-Item "$dstP\$($_.Replace('/','\'))" -ea 0 }
  $log="C:\aam_lab\out\log\e6_repair_$tag.jsonl"
  $a=@('copy',$src,$dst,'--files-from-raw','C:\aam_lab\out\e6_list.txt','--ignore-times','--backup-dir',"$root\_versions\repair_$tag",'--use-json-log','--log-file',$log,'--log-level','INFO','--retries','1','--retries-sleep','5s','--skip-links','--ignore-case-sync','--checkers','4','--transfers','4'); if($nt){$a+='--no-traverse'}
  $r=Run-Rc $log $a; $s=Sum-Log $log
  "repair exit=$($r.exit) secs=$($r.secs)  $(Fmt-Counts $s)"; $s.errors|%{"  ERR: $_"}
  $vers=@(Lsf "$root\_versions\repair_$tag" 'p'); "  backup-dir files=$($vers.Count)"
  $c=& $rc check $src $dst --one-way --files-from-raw C:\aam_lab\out\e6_list.txt --config C:\aam_lab\none.conf 2>&1|select -last 1; "  recheck exit=$LASTEXITCODE $c"
  # wrongly copied extras? count files copied
}
"ALL DONE"
