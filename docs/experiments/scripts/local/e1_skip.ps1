# E1: source-read errors (A10 locally), negatives (a)-(d), rerun with --exclude-from, retries 1 vs 3.
. "$PSScriptRoot\lib.ps1"
$E1="$Lab\e1"
$ml=-join ([char[]](0x0D2E,0x0D32,0x0D2F,0x0D3E,0x0D33,0x0D02))

function New-Fixture($name){
  $b="$E1\$name"; Reset-Dir $b
  $o=[ordered]@{Base=$b;Src="$b\src";Nas="$b\nas";Main="$b\nas\FY26-27";Ver="$b\nas\_versions"}
  [pscustomobject]$o
}
function Seed($fx){
  $s=$fx.Src
  foreach($f in 'plain.txt','deleted.txt','unchanged.txt','work\locked excl.txt','work\range.dat','work\denied.txt','work\a[1] {x,y}.txt',"$ml\$ml [2].txt",'shut\inside.txt','shut\sub\deep.txt','shut\will_be_deleted.txt','dst\over.txt','dst\del.txt'){ Put "$s\$f" 'v1' }
  New-Item -ItemType Directory -Force $fx.Ver | Out-Null
  Invoke-Sync "$($fx.Name)-seed" $s $fx.Main "$($fx.Ver)\s0" | Out-Null
}
function Change($fx){
  $s=$fx.Src
  foreach($f in 'plain.txt','work\locked excl.txt','work\range.dat','work\denied.txt','work\a[1] {x,y}.txt',"$ml\$ml [2].txt",'shut\inside.txt','shut\sub\deep.txt','dst\over.txt'){ Put "$s\$f" 'version two' }
  Remove-Item "$s\deleted.txt","$s\shut\will_be_deleted.txt","$s\dst\del.txt"
  Put "$s\new.txt" 'brand new'
}
function Summ($r){ "  exit=$($r.Exit) secs=$($r.Secs)" }
function Dest-State($fx){ "  main:"; Tree $fx.Main | %{ "    $_" }; "  versions:"; Tree $fx.Ver | %{ "    $_" } }

"##### E1 main case: source-read errors, retries 1"
$fx=New-Fixture 'main'; $fx|Add-Member Name 'e1main'; Seed $fx; Change $fx
$rel=@()
$rel+=Hold excl "$($fx.Src)\work\locked excl.txt"
$rel+=Hold excl "$($fx.Src)\$ml\$ml [2].txt"
$rel+=Hold range "$($fx.Src)\work\range.dat"
$rel+=Hold denyRead "$($fx.Src)\work\denied.txt"
$rel+=Hold denyList "$($fx.Src)\shut"
try{
  $r1=Invoke-Sync 'e1_first_run_retries1' $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1
  Summ $r1; "  error lines:"; Show-Errors $r1.Log
  "  final stats:"; (Final-Stats $r1.Log) | ConvertTo-Json -Compress
  Dest-State $fx
  # exclude list from log
  $set=[ordered]@{}
  foreach($j in (Err-Lines $r1.Log)){
    if($j.level -ne 'error' -or -not $j.object){continue}
    $o=$j.object -replace '/','\'
    if($j.msg -match '^failed to open directory|^error reading source directory'){ $set['/'+(Esc $j.object)+'/**']=1 }
    elseif($j.msg -match '^Failed to copy|^Failed to calculate src hash'){ $set['/'+(Esc $j.object)]=1 } }
  $ex=@($set.Keys); $xf="$Lab\logs\e1_excludes.txt"; [IO.File]::WriteAllLines($xf,[string[]]$ex,(New-Object Text.UTF8Encoding($false)))
  "  exclude list ($($ex.Count)):"; $ex|%{ "    $_" }
  $r2=Invoke-Sync 'e1_rerun_exclude' $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1 -Extra @('--exclude-from',$xf)
  "  RERUN"; Summ $r2; "  error lines:"; Show-Errors $r2.Log
  "  final stats:"; (Final-Stats $r2.Log) | ConvertTo-Json -Compress
  Dest-State $fx
} finally { $rel|%{ & $_ } }
"  -- released, next night"
$r3=Invoke-Sync 'e1_next_night' $fx.Src $fx.Main "$($fx.Ver)\s2" 'nas' 1; Summ $r3; Show-Errors $r3.Log; Dest-State $fx

"`n##### E1 retries 1 vs 3 (fresh identical fixtures)"
foreach($n in 1,3){
  $fx=New-Fixture "ret$n"; $fx|Add-Member Name "e1ret$n"; Seed $fx; Change $fx
  $rel=@(); $rel+=Hold excl "$($fx.Src)\work\locked excl.txt"; $rel+=Hold range "$($fx.Src)\work\range.dat"; $rel+=Hold denyRead "$($fx.Src)\work\denied.txt"; $rel+=Hold denyList "$($fx.Src)\shut"
  try{
    $r=Invoke-Sync "e1_retries$n" $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' $n
    "  retries=$n"; Summ $r; "  error lines (deduped, all attempts):"; Show-Errors $r.Log -Dedup
    "  number of error/warning lines: $((Err-Lines $r.Log|measure).Count)"
    "  final stats:"; (Final-Stats $r.Log) | ConvertTo-Json -Compress
    Dest-State $fx
  } finally { $rel|%{ & $_ } }
}

"`n##### E1 negatives (must NOT trigger a rerun)"
# (a) destination file held open
foreach($h in 'excl','shareR'){
  $fx=New-Fixture "negA$h"; $fx|Add-Member Name "e1neg_a_$h"; Seed $fx; Change $fx
  $rel=Hold $h "$($fx.Main)\dst\over.txt"; $rel2=Hold $h "$($fx.Main)\dst\del.txt"
  try{ $r=Invoke-Sync "e1_neg_a_dst_held_$h" $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1
    "  (a) destination files over.txt and del.txt held open ($h)"; Summ $r; Show-Errors $r.Log; Dest-State $fx
  } finally { & $rel; & $rel2 }
}
# (b) _versions unwritable
$fx=New-Fixture 'negB'; $fx|Add-Member Name 'e1neg_b'; Seed $fx; Change $fx
$rel=Hold denyCreate $fx.Ver
try{ $r=Invoke-Sync 'e1_neg_b_versions_denied' $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1
  "  (b) _versions denies file and folder creation"; Summ $r; Show-Errors $r.Log; Dest-State $fx
} finally { & $rel }
# (c) source root missing
$fx=New-Fixture 'negC'; $fx|Add-Member Name 'e1neg_c'; Seed $fx; Change $fx
$r=Invoke-Sync 'e1_neg_c_source_missing' "$($fx.Base)\nosuchsource" $fx.Main "$($fx.Ver)\s1" 'nas' 1
"  (c) source root missing"; Summ $r; Show-Errors $r.Log; Dest-State $fx
# (d) destination main denies file creation
$fx=New-Fixture 'negD'; $fx|Add-Member Name 'e1neg_d'; Seed $fx; Change $fx
Put "$($fx.Src)\toplevel.txt" 'v1'; Invoke-Sync 'e1_neg_d_seed2' $fx.Src $fx.Main "$($fx.Ver)\s0b" | Out-Null; Put "$($fx.Src)\toplevel.txt" 'version two'; Put "$($fx.Src)\newtop.txt" 'new'
$rel=Hold denyCreate $fx.Main
try{ $r=Invoke-Sync 'e1_neg_d_main_denied' $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1
  "  (d) main folder denies file/folder creation (top level)"; Summ $r; Show-Errors $r.Log; Dest-State $fx
} finally { & $rel }
