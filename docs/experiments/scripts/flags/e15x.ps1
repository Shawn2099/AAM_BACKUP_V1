# Extras on the share: (1) deletion-count rule: Moved-into-backup-dir lines = true deletions, normal and cut-off night; (2) same-size-change test without --modify-window, 20 cycles.
. C:\aam_lab\scripts\flags_lib.ps1
$src='E:\aam_lab\e15\src'; Reset-Dir 'E:\aam_lab\e15'; Reset-Dir 'F:\aam_lab\e15'; $root="$Share\e15\d"
foreach($d in 0..9){ foreach($j in 0..199){ Blob "$src\d$d\f$j.dat" 0 1 } }
foreach($d in 0..9){ foreach($j in 0..199){ [IO.File]::WriteAllText("$src\d$d\f$j.dat","file $d $j "+('x'*($j+5))) } }
Blob "$src\big\b1.bin" 600 5; Blob "$src\big\b2.bin" 600 6; Blob "$src\big\b3.bin" 600 7; Blob "$src\big\b4.bin" 600 8
$n=0; $log='C:\aam_lab\out\log\e15_first.jsonl'; $r=Run-Rc $log (NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\r0"); "first: exit=$($r.exit) $(Fmt-Counts (Sum-Log $log))"
function Del-Test($label,$ndel,$nchg,[bool]$cut){
  $script:n++; 1..$ndel|%{ Remove-Item "$src\d1\f$($_+100).dat" -ea 0 } ; 
  1..$nchg|%{ [IO.File]::WriteAllText("$src\d2\f$($_).dat","changed $label $_ "+('y'*($_+5))) }
  if($cut){ 0..3|%{ $k=$_+1; $p="$src\big\b$k.bin"; $fs=[IO.File]::Open($p,'Open','ReadWrite'); $fs.WriteByte(7+$script:n); $fs.Close(); (Get-Item $p).LastWriteTime=Get-Date } }
  $log="C:\aam_lab\out\log\e15_$label.jsonl"; $kw=@{}; if($cut){ $kw.dur=5; $kw.Bw='20M' }
  $r=Run-Rc $log (NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\r$($script:n)" @kw)
  $moved=@(); foreach($l in [IO.File]::ReadLines($log)){ if($l -match '"msg":"Moved into backup dir".*?"object":"([^"]*)"' -or $l -match '"object":"([^"]*)".*?"msg":"Moved into backup dir"'){ $moved+=$Matches[1] } }
  $st=@([IO.File]::ReadLines($log)|?{ $_ -match '"deletes":' }|select -last 1); $dl=if($st){ if($st[0] -match '"deletes":(\d+)'){$Matches[1]} }
  "[$label] true deletions=$ndel changed=$nchg cut=$cut exit=$($r.exit) secs=$($r.secs)  'Moved into backup dir' lines=$($moved.Count) distinct objects=$(@($moved|sort -Unique).Count) stats.deletes=$dl  $(Fmt-Counts (Sum-Log $log))"
}
Del-Test 'del5_chg20' 5 20 $false
Del-Test 'del30_chg100' 30 100 $false
Del-Test 'del10_cut' 10 100 $true
# rerun to finish
$log='C:\aam_lab\out\log\e15_finish.jsonl'; $r=Run-Rc $log (NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\rfin"); "finish rerun exit=$($r.exit)  $(Fmt-Counts (Sum-Log $log))"
# ---- same-size change, no --modify-window, 20 cycles
$s2='E:\aam_lab\e15\cyc'; New-Item -ItemType Directory -Force $s2|Out-Null; $p="$s2\same.txt"; $rnd=New-Object Random(5)
$t=Get-Date; [IO.File]::WriteAllText($p,'AAAAAAAAAAAAAAAAAAAA'); (Get-Item $p).LastWriteTime=$t
$log='C:\aam_lab\out\log\e15_cyc0.jsonl'; $r=Run-Rc $log (NasArgs $s2 "$Share\e15\cyc_d\FY26-27" $log -bk "$Share\e15\cyc_d\_versions\r0")
$ok=0; $res=@()
foreach($c in 1..20){
  $delta=0.1+$rnd.NextDouble()*2.9; $t=$t.AddSeconds($delta)
  [IO.File]::WriteAllText($p,(([char](65+$c%26)).ToString()*20)); (Get-Item $p).LastWriteTime=$t
  $log="C:\aam_lab\out\log\e15_cyc$c.jsonl"; $r=Run-Rc $log (NasArgs $s2 "$Share\e15\cyc_d\FY26-27" $log -bk "$Share\e15\cyc_d\_versions\r$c")
  $d=[IO.File]::ReadAllText('F:\aam_lab\e15\cyc_d\FY26-27\same.txt'); $good=($d -eq [IO.File]::ReadAllText($p)); if($good){$ok++}; $res+="$c(d=$([math]::Round($delta,2))s,exit=$($r.exit),$(if($good){'copied'}else{'MISSED'}))"
}
"same-size cycles copied: $ok of 20 ; $($res -join ' ')"
# idle reruns
$tr=0; foreach($c in 1..20){ $log="C:\aam_lab\out\log\e15_idle$c.jsonl"; $r=Run-Rc $log (NasArgs "E:\aam_lab\e15\src" "$root\FY26-27" $log -bk "$root\_versions\ridle$c"); $s=Sum-Log $log; $tr+=[int]$s.counts['Copied']+[int]$s.counts['Moved into backup dir'] }
"20 idle reruns on unchanged tree: total Copied+moved-into-backup lines=$tr"
"ALL DONE"
