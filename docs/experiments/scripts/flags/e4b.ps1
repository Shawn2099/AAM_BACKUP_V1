# E4b/E7b: isolate the odd-name findings of e4.ps1 (Unicode forms, trailing space/dot) and redo the case-only renames properly (cmd ren).
. C:\aam_lab\scripts\flags_lib.ps1
function Esc($s){ -join ($s.ToCharArray()|%{ if([int]$_ -ge 32 -and [int]$_ -le 126){$_}else{ '\u{0:x4}' -f [int]$_ } }) }
function WriteF($p,$txt){ [IO.File]::WriteAllText("\\?\$p",$txt) }
function MkD($p){ [void][IO.Directory]::CreateDirectory("\\?\$p") }
function ListT($base){ $o=@(); $stack=New-Object Collections.Stack; $stack.Push("\\?\$base")
  while($stack.Count){ $d=$stack.Pop(); foreach($e in [IO.Directory]::EnumerateFileSystemEntries($d)){ $n=$e.Substring(("\\?\$base").Length+1)
     if([IO.Directory]::Exists($e)){ $stack.Push($e); $o+="DIR  $((Esc $n))" } else { $o+="FILE $((Esc $n)) size=$((New-Object IO.FileInfo $e).Length)" } } }; $o|sort }
function Msgs($log){ [IO.File]::ReadLines($log)|?{ $_ -match '"level":"(warning|error|notice|critical)"' -and $_ -notmatch '"stats"' -and $_ -notmatch 'Config file' }|%{ $m=($_ -replace '^.*"msg":"','') -replace '","(object|objectType|source|time)".*$',''; "    [$((($_ -replace '^.*"level":"','') -replace '".*$',''))] $((Esc $m).Substring(0,[Math]::Min(230,(Esc $m).Length)))" }|select -first 8 }
$NFC="caf$([char]0xe9)"; $NFD="cafe$([char]0x301)"
function Sync1($tag,$src,$ics,$n=1){
  $dstP="F:\aam_lab\e4b\d_$tag"; $root="$Share\e4b\d_$tag"; $log="C:\aam_lab\out\log\e4b_${tag}_$n.jsonl"
  $kw=@{}; if(-not $ics){ $kw.NoIcs=$true }
  $r=Run-Rc $log (NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\run$n" @kw -Extra @('--log-level','DEBUG'))
  $s=Sum-Log $log; "  sync$n [$tag] exit=$($r.exit) $(Fmt-Counts $s)"; Msgs $log
  "  main:"; ListT "$dstP\FY26-27" | %{ "    $_" }
  if(Test-Path "$dstP\_versions"){ "  versions:"; ListT "$dstP\_versions" | %{ "    $_" } }
}
Reset-Dir 'E:\aam_lab\e4b'; Reset-Dir 'F:\aam_lab\e4b'
"=== U1 NFC only (cafe-acute precomposed)"; $s='E:\aam_lab\e4b\u1'; MkD $s; WriteF "$s\$NFC.txt" 'NFC'; Sync1 'u1' $s $true
"=== U2 NFD only"; $s='E:\aam_lab\e4b\u2'; MkD $s; WriteF "$s\$NFD.txt" 'NFD'; Sync1 'u2' $s $true
"=== U3 both NFC and NFD files in the source"; $s='E:\aam_lab\e4b\u3'; MkD $s; WriteF "$s\$NFC.txt" 'NFC content'; WriteF "$s\$NFD.txt" 'NFD content longer'; Sync1 'u3' $s $true
"=== U3 source listing"; ListT $s | %{ "    $_" }
"=== T1 trailing dot file only"; $s='E:\aam_lab\e4b\t1'; MkD $s; WriteF "$s\trail." 'dot'; WriteF "$s\ok.txt" 'ok'; Sync1 't1' $s $true
"=== T2 trailing space file only (no extension)"; $s='E:\aam_lab\e4b\t2'; MkD $s; WriteF "$s\trail " 'space'; WriteF "$s\ok.txt" 'ok'; Sync1 't2' $s $true
"=== T3 deleted-file protection: after T1, delete ok2.txt at source, does the sync still delete? (IO errors block deletes)"
$s='E:\aam_lab\e4b\t1'; WriteF "$s\gone.txt" 'gone'; Sync1 't1' $s $true 2; Remove-Item "\\?\$s\gone.txt"; Sync1 't1' $s $true 3
# ---- E7b case-only and Unicode-form renames
foreach($ics in $true,$false){
  $tag=if($ics){'ics'}else{'noics'}; $s7="E:\aam_lab\e4b\r_$tag"; MkD $s7
  Blob "$s7\Report.bin" 3 1; WriteF "$s7\$NFC.txt" 'unicode'; WriteF "$s7\keep.txt" 'k'; MkD "$s7\FolderA"; WriteF "$s7\FolderA\x.txt" 'x'; Blob "$s7\Other.bin" 3 2
  "=== E7b $tag first backup"; Sync1 "r_$tag" $s7 $ics 1
  cmd /c "ren `"$s7\Report.bin`" report.bin"; cmd /c "ren `"$s7\FolderA`" FOLDERA"; cmd /c "ren `"$s7\Other.bin`" OTHER.bin"
  [IO.File]::AppendAllText("$s7\OTHER.bin",'edited')                       # case-only rename plus content change
  Rename-Item "\\?\$s7\$NFC.txt" "$NFD.txt"                                # NFC -> NFD rename
  "  source after renames:"; ListT $s7 | %{ "    $_" }
  "=== E7b $tag after renames, sync 2"; Sync1 "r_$tag" $s7 $ics 2
  $c=& $rc check $s7 "$Share\e4b\d_r_$tag\FY26-27" --config C:\aam_lab\none.conf 2>&1 | select -last 2; "  full check exit=$LASTEXITCODE $($c -join ' | ')"
  "=== E7b $tag sync 3 (idempotence)"; Sync1 "r_$tag" $s7 $ics 3
}
"ALL DONE"
