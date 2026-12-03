# E2: evaluate deletion-counting rules on the logs + truth files written by e2_run.ps1.
. "$PSScriptRoot\lib.ps1"
foreach($name in 'nas_small','nas_large','nas_cut','cloud_small','cloud_large','cloud_cut'){
  $log="$Lab\logs\e2_$name.jsonl"; if(-not (Test-Path $log)){continue}
  $t=Get-Content "$Lab\logs\e2_$name.truth.json" -Raw -Encoding UTF8|ConvertFrom-Json
  $ncf="$Lab\logs\e2_$name.notcopied.json"; $nc=@(); if(Test-Path $ncf){ $nc=@(Get-Content $ncf -Raw -Encoding UTF8|ConvertFrom-Json)|?{$_} }
  $D=@($t.D); $C=@($t.C); $R=@($t.R|%{ $_[0] })
  $L=Read-Log $log | ?{ -not $_.stats }
  $st=Final-Stats $log
  $flav= if($name -like 'cloud*'){'cloud'}else{'nas'}
  "=== $name  truth: D=$($D.Count) C=$($C.Count) N=$(@($t.N).Count) R=$($R.Count)  queued-not-copied=$(@($nc).Count)   stats: deletes=$($st.deletes) renames=$($st.renames) transfers=$($st.transfers) checks=$($st.checks) serverSideMoves=$($st.serverSideMoves)"
  $moveBd =@($L|?{ $_.msg -eq 'Moved into backup dir' }|%{ $_.object })
  $moveSS =@($L|?{ $_.msg -eq 'Moved (server-side)' }|%{ $_.object })
  $copied =@($L|?{ $_.msg -like 'Copied*' }|%{ $_.object })
  $deleted=@($L|?{ $_.msg -eq 'Deleted' }|%{ $_.object })
  $renTo  =@($L|?{ $_.msg -like 'Moved (server-side) to:*' }|%{ $_.object })
  $renFrom=@($L|?{ $_.msg -like 'Renamed from*' }|%{ $_.object })
  if($flav -eq 'nas'){
    $sameSet={ param($a,$b) (@($a|sort -unique) -join '|') -eq (@($b|sort -unique) -join '|') }
    "  naive 1: count all 'Moved (server-side)' (plain, into backup) = $($moveSS.Count)  (D+C = $($D.Count+$C.Count))"
    "  naive 2: 'Moved (server-side)' objects with no 'Copied' line for the same object = $(@($moveSS|?{ $copied -notcontains $_ }).Count)  (D + queued-not-copied = $($D.Count+@($nc).Count))"
    "  rule A : lines with msg == 'Moved into backup dir' = $($moveBd.Count);  object set equals truth D: $(& $sameSet $moveBd $D)"
    "  rule A': A minus objects that still exist at the source: $(@($moveBd|?{ -not (Test-Path ""$Lab\e2\$name\src\$($_ -replace '/','\')"") }).Count)"
    "  stats.deletes = $($st.deletes) (equals D: $($st.deletes -eq $D.Count));  stats.renames = $($st.renames) (= D + C + R = $($D.Count+$C.Count+$R.Count) in a full run)"
    "  rename lines: 'Moved (server-side) to:' objects=$($renTo.Count), 'Renamed from' objects=$($renFrom.Count); set of 'to:' objects equals old names of R: $(& $sameSet $renTo $R)"
    "  plain moves cover: all D in set: $(@($D|?{ $moveSS -notcontains $_ }).Count -eq 0); all C in set: $(@($C|?{ $moveSS -notcontains $_ }).Count -eq 0)"
    "  queued-not-copied objects: all have a plain move and no copy line: $(@($nc|?{ ($moveSS -contains $_) -and ($copied -notcontains $_) }).Count) of $(@($nc).Count); any of them has a 'Moved into backup dir': $(@($nc|?{ $moveBd -contains $_ }).Count)"
  } else {
    "  rule : lines with msg == 'Deleted' = $($deleted.Count) ; stats.deletes = $($st.deletes) ; D = $($D.Count), R (old names deleted, new names uploaded) = $($R.Count) ; D+R = $($D.Count+$R.Count)"
    "  'Deleted' object set equals D + old rename names: $((@($deleted|sort -unique) -join '|') -eq (@($D+$R|sort -unique) -join '|'))"
    "  changed files are logged as 'Copied (replaced existing)': $(@($L|?{ $_.msg -eq 'Copied (replaced existing)' }).Count) (C = $($C.Count); queued-not-copied = $(@($nc).Count))"
  }
  "  samples:"
  foreach($m in 'Moved into backup dir','Moved (server-side)','Moved (server-side) to:*','Renamed from*','Copied (new)','Copied (replaced existing)','Deleted'){
    $s=$L|?{ $_.msg -like $m }|select -first 1; if($s){ "    " + ($s | select level,msg,object,objectType,source | ConvertTo-Json -Compress) } }
}
