# Destination file held open (through the same path rclone uses) while rclone must overwrite, delete, rename it.
param($kind,$holds)
. C:\aam_lab\scripts\lib.ps1
foreach($h in $holds -split '\+'){
  $case="dst-$h"; $src="E:\aam_lab\a\$kind-$case"; Reset-Dir $src; Reset-Dir (PhysFor $kind $case); $script:runNo=0
  $root=RootFor $kind $case
  Put "$src\d\over.txt" 'over v1'; Put "$src\d\del.txt" 'del v1 xx'; Put "$src\d\ren.txt" 'ren v1 xxxx'; Put "$src\d\plain.txt" 'p1'
  "=== $kind destination held: $h"
  Run-Nas $src $root "$kind-$case"
  Put "$src\d\over.txt" 'over version TWO'; Remove-Item "$src\d\del.txt"; Rename-Item "$src\d\ren.txt" 'renamed.txt'; Put "$src\d\plain.txt" 'plain two'
  $rel=@(); foreach($f in 'over','del','ren'){ $rel+=Hold $h "$root\FY26-27\d\$f.txt" }
  try{ Run-Nas $src $root "$kind-$case"; Show-Dest $kind $case } finally{ $rel|%{ & $_ } }
  "  -- released"
  Run-Nas $src $root "$kind-$case"; Show-Dest $kind $case
}
