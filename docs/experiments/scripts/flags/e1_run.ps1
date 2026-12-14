# E1/E2: cut-off sync variants. usage: e1_run.ps1 a b c d fa fd e2a e2d
param([string]$list)
. C:\aam_lab\scripts\flags_lib.ps1
$names=$list -split '[ ,]+'
$src='E:\aam_lab\e1\src'; $w='F:\aam_lab\e1\w'; $root="$Share\e1\w"
$changed=[IO.File]::ReadAllLines('C:\aam_lab\out\e1_changed.txt'); $deleted=[IO.File]::ReadAllLines('C:\aam_lab\out\e1_deleted.txt'); $renamed=[IO.File]::ReadAllLines('C:\aam_lab\out\e1_renamed.txt')
function ToDict($lines){ $h=@{}; foreach($l in $lines){ if($l){ $p=$l.Split('|'); $h[$p[0]]=($p[1..($p.Count-1)] -join '|') } }; $h }
$srcL=ToDict (Lsf $src 'pst')
function Analyze(){
  $m=ToDict (Lsf "$root\FY26-27" 'pst'); $v=@(Lsf "$root\_versions" 'p')
  $absent=@($changed|?{ -not $m.ContainsKey($_) }); $absentBig=@($absent|?{$_ -like 'a_big/*'})
  $updSmall=@($changed|?{ $_ -notlike 'a_big/*' -and $m.ContainsKey($_) -and $m[$_] -eq $srcL[$_] }).Count
  $delLeft=@($deleted|?{ $m.ContainsKey($_) }).Count
  $renOk=@($renamed|?{ $m.ContainsKey($_.Replace('.dat','_r.dat')) -and -not $m.ContainsKey($_) }).Count
  $missing=0;$diff=0;foreach($k in $srcL.Keys){ if(-not $m.ContainsKey($k)){$missing++} elseif($m[$k] -ne $srcL[$k]){$diff++} }
  $extra=@($m.Keys|?{ -not $srcL.ContainsKey($_) }).Count
  [pscustomobject]@{absent=$absent.Count;absentBig=$absentBig.Count;updatedSmall=$updSmall;delLeftInMain=$delLeft;renamedApplied=$renOk;versionsFiles=$v.Count;missingVsSrc=$missing;sizeOrTimeDiff=$diff;extraInMain=$extra}
}
function Prep(){ Reset-Dir $w; robocopy 'F:\aam_lab\e1\base\FY26-27' "$w\FY26-27" /MIR /MT:16 /R:1 /W:1 /NFL /NDL /NJH /NJS /NP /COPY:DAT /DCOPY:T | Out-Null }
foreach($n in $names){
  "=== VARIANT $n  [$(Now)]"
  Prep
  $log="C:\aam_lab\out\log\e1_$n.jsonl"; $bk="$root\_versions\run1"; $dst="$root\FY26-27"
  $full = $n -like 'f*'
  $kw=@{}
  if($n -in 'b','c','d','fd','e2d'){ $kw.NoCheckFirst=$true }
  if($n -eq 'c'){ $kw.Backlog=1000 }
  if($n -in 'd','fd','e2d'){ $kw.Backlog=100 }
  if($n -like 'e2*'){ $kw.Suffix='.aam'; $bk='' }
  if(-not $full){ $kw.dur=180; $kw.Bw='20M' }
  $a=NasArgs $src $dst $log -bk $bk @kw
  "cmd: rclone $($a -join ' ')"
  $r=Run-Rc $log $a
  $s=Sum-Log $log
  "RUN1 exit=$($r.exit) secs=$($r.secs)  $(Fmt-Counts $s)"; if($s.errors.Count){ "  errors: $($s.errors -join ' || ')" }
  $an=Analyze; "AFTER RUN1: " + (($an.psobject.Properties|%{ "$($_.Name)=$($_.Value)" }) -join '  ')
  Copy-Item $log "C:\aam_lab\out\log\keep_e1_$n.jsonl" -ea 0
  if(-not $full){
    $log2="C:\aam_lab\out\log\e1_${n}_rerun.jsonl"
    $kw2=@{}; if($n -like 'e2*'){ $kw2.Suffix='.aam'; $bk2='' } else { $bk2="$root\_versions\run2" }
    $a2=NasArgs $src $dst $log2 -bk $bk2 @kw2
    $r2=Run-Rc $log2 $a2; $s2=Sum-Log $log2
    "RERUN (product flags, no cut) exit=$($r2.exit) secs=$($r2.secs)  $(Fmt-Counts $s2)"
    $an2=Analyze; "AFTER RERUN: " + (($an2.psobject.Properties|%{ "$($_.Name)=$($_.Value)" }) -join '  ')
    if($n -in 'a','d'){ & $rc check $src $dst --include '/a_big/**' --one-way --config C:\aam_lab\none.conf 2>&1 | select -last 2; "check bigs exit=$LASTEXITCODE" }
  } else { $an2=Analyze; "AFTER FULL: " + (($an2.psobject.Properties|%{ "$($_.Name)=$($_.Value)" }) -join '  ') }
}
"ALL DONE"
