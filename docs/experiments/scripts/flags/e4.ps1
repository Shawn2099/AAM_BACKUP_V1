# E4 + E7: odd names to the share (product NAS flags), with and without --ignore-case-sync; then case-only and Unicode-form renames.
. C:\aam_lab\scripts\flags_lib.ps1
function Esc($s){ -join ($s.ToCharArray()|%{ if([int]$_ -ge 32 -and [int]$_ -le 126){$_}else{ '\u{0:x4}' -f [int]$_ } }) }
function WriteF($p,$txt){ [IO.File]::WriteAllText("\\?\$p",$txt) }
function MkD($p){ [void][IO.Directory]::CreateDirectory("\\?\$p") }
function ListT($base){ $o=@(); $stack=New-Object Collections.Stack; $stack.Push("\\?\$base")
  while($stack.Count){ $d=$stack.Pop(); foreach($e in [IO.Directory]::EnumerateFileSystemEntries($d)){ $n=$e.Substring(("\\?\$base").Length+1)
     if([IO.Directory]::Exists($e)){ $stack.Push($e) } else { $o+="$((Esc $n)) [len $($n.Length)] size=$((New-Object IO.FileInfo $e).Length)" } } }; $o|sort }
$src='E:\aam_lab\e4\src'
function BuildSrc(){
  Reset-Dir 'E:\aam_lab\e4'; New-Item -ItemType Directory -Force $src|Out-Null
  WriteF "$src\plain.txt" 'plain'
  WriteF "$src\trailing space .txt " 'trailing space in file name (after .txt)'
  WriteF "$src\trailing dot." 'trailing dot'
  MkD "$src\dir with trailing space "; WriteF "$src\dir with trailing space \inside.txt" 'in space dir'
  MkD "$src\dir with trailing dot."; WriteF "$src\dir with trailing dot.\inside.txt" 'in dot dir'
  WriteF "$src\aux.txt" 'reserved device name aux'
  $mal=[string]([char]0x0d15)+[char]0x0d47+[char]0x0d30+[char]0x0d33+[char]0x0d02   # Malayalam "kerala"
  WriteF "$src\$mal.txt" 'malayalam name'; MkD "$src\$mal"; WriteF "$src\$mal\$($mal)2.txt" 'malayalam dir'
  WriteF "$src\caf$([char]0xe9).txt" 'NFC e-acute'; WriteF "$src\cafe$([char]0x301).txt" 'NFD e + combining acute'
  # 270-char path: 9 folders of 28 chars + file
  $p=$src; 1..9|%{ $p="$p\"+('d'+$_+('x'*26)) }; MkD $p; WriteF "$p\file270.txt" 'path about 270'
  $len270=("$p\file270.txt").Length - $src.Length
  # 1000-char path: 6 folders of 160 chars
  $p=$src; 1..6|%{ $p="$p\"+('L'+$_+('y'*158)) }; MkD $p; WriteF "$p\file1000.txt" 'path about 1000'
  $len1000=("$p\file1000.txt").Length - $src.Length
  "built source; relative path lengths: p270=$len270 p1000=$len1000"
}
BuildSrc
"SOURCE LISTING:"; ListT $src | %{ "  $_" }
foreach($ics in $true,$false){
  $tag=if($ics){'ics'}else{'noics'}; $dstP="F:\aam_lab\e4\dst_$tag"; $root="$Share\e4\dst_$tag"
  Reset-Dir $dstP
  "=== E4 $tag  [$(Now)]"
  $log="C:\aam_lab\out\log\e4_$tag.jsonl"
  $kw=@{}; if(-not $ics){ $kw.NoIcs=$true }
  $a=NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\run1" @kw
  $r=Run-Rc $log $a; $s=Sum-Log $log
  "sync exit=$($r.exit) secs=$($r.secs)  $(Fmt-Counts $s)"; if($s.errors.Count){ $s.errors|%{"  ERR: $_"} }
  "DEST LISTING:"; ListT "$dstP\FY26-27" | %{ "  $_" }
  $c=& $rc check "\\?\$src" "$root\FY26-27" --config C:\aam_lab\none.conf --combined "C:\aam_lab\out\e4_chk_$tag.txt" 2>&1 | select -last 3
  "full check exit=$LASTEXITCODE; $($c -join ' | ')"; Get-Content "C:\aam_lab\out\e4_chk_$tag.txt" | %{ "  chk: $(Esc $_)" } | select -first 20
  $rr=Run-Rc "C:\aam_lab\out\log\e4_${tag}_2.jsonl" (NasArgs $src "$root\FY26-27" "C:\aam_lab\out\log\e4_${tag}_2.jsonl" -bk "$root\_versions\run2" @kw)
  "idempotent rerun exit=$($rr.exit) $(Fmt-Counts (Sum-Log $rr.log))"
  # restore into a local folder
  $rest="E:\aam_lab\e4\restore_$tag"; Reset-Dir $rest
  $log3="C:\aam_lab\out\log\e4_${tag}_restore.jsonl"
  $rs=Run-Rc $log3 @('copy',"$root\FY26-27",$rest,'--ignore-existing','--use-json-log','--log-file',$log3,'--log-level','INFO','--retries','1','--retries-sleep','5s','--skip-links')
  "restore exit=$($rs.exit)  $(Fmt-Counts (Sum-Log $log3))"
  "RESTORE LISTING:"; ListT $rest | %{ "  $_" }
  $a1=ListT $src; $a2=ListT $rest; "restore equals source name list: $(-not (Compare-Object $a1 $a2))"
}
# ---- E7: case-only and Unicode-form renames
foreach($ics in $true,$false){
  $tag=if($ics){'ics'}else{'noics'}; $s7='E:\aam_lab\e7\src'; $dstP="F:\aam_lab\e7\dst_$tag"; $root="$Share\e7\dst_$tag"
  Reset-Dir 'E:\aam_lab\e7'; Reset-Dir $dstP; New-Item -ItemType Directory -Force $s7|Out-Null
  $nfc="caf$([char]0xe9).txt"; $nfd="cafe$([char]0x301).txt"
  Blob "$s7\Report.bin" 3 1; WriteF "$s7\$nfc" 'unicode'; WriteF "$s7\keep.txt" 'k'; MkD "$s7\FolderA"; WriteF "$s7\FolderA\x.txt" 'x'
  $kw=@{}; if(-not $ics){ $kw.NoIcs=$true }
  $log="C:\aam_lab\out\log\e7_${tag}_1.jsonl"; $r=Run-Rc $log (NasArgs $s7 "$root\FY26-27" $log -bk "$root\_versions\run1" @kw); "=== E7 $tag first: exit=$($r.exit)"
  Rename-Item "$s7\Report.bin" 'report.bin'               # case-only rename
  Rename-Item "\\?\$s7\$nfc" $nfd                          # NFC -> NFD rename
  Rename-Item "$s7\FolderA" 'FOLDERA'                      # case-only folder rename
  foreach($n in 2,3){
    $log="C:\aam_lab\out\log\e7_${tag}_$n.jsonl"; $r=Run-Rc $log (NasArgs $s7 "$root\FY26-27" $log -bk "$root\_versions\run$n" @kw); $s=Sum-Log $log
    "sync $n exit=$($r.exit) secs=$($r.secs)  $(Fmt-Counts $s)"; $s.errors|%{"  ERR: $_"}
    "  main:"; ListT "$dstP\FY26-27" | %{ "    $_" }
    "  versions:"; if(Test-Path "$dstP\_versions"){ ListT "$dstP\_versions" | %{ "    $_" } }
  }
  $c=& $rc check $s7 "$root\FY26-27" --config C:\aam_lab\none.conf 2>&1 | select -last 2; "  full check exit=$LASTEXITCODE $($c -join ' | ')"
  "  report.bin md5 src=$((Get-FileHash $s7\report.bin -Algorithm MD5).Hash) dst=$(try{(Get-FileHash (Get-ChildItem "$dstP\FY26-27" -Filter 'report.bin'|select -first 1).FullName -Algorithm MD5).Hash}catch{'n/a'})"
}
"ALL DONE"
