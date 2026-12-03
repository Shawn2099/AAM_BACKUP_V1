# A1/A2: held or denied SOURCE file. good backup, edit, hold, backup, release, backup.
param($kind,$holds,$variant='edited')
. C:\aam_lab\scripts\lib.ps1
foreach($h in $holds -split '\+'){
  $case="src-$h-$variant"; $src="E:\aam_lab\a\$kind-$case"; Reset-Dir $src; Reset-Dir (PhysFor $kind $case); $script:runNo=0
  Put "$src\work\held.txt" 'old'; Put "$src\other\plain.txt" 'old'; Put "$src\other\removed.txt" 'old'
  "=== $kind $h $variant"
  Run-Nas $src (RootFor $kind $case) "$kind-$case"
  Put "$src\other\plain.txt" 'edited today'; Remove-Item "$src\other\removed.txt"
  if($variant -eq 'edited'){ Put "$src\work\held.txt" 'edited today (held)'; Put "$src\work\new_held.txt" 'created today' }
  $r1=Hold $h "$src\work\held.txt"; $r2=if($variant -eq 'edited'){Hold $h "$src\work\new_held.txt"}else{{}}
  try{ Run-Nas $src (RootFor $kind $case) "$kind-$case"; Show-Dest $kind $case } finally{ & $r1; & $r2 }
  "  -- released"
  Run-Nas $src (RootFor $kind $case) "$kind-$case"; Show-Dest $kind $case
}
