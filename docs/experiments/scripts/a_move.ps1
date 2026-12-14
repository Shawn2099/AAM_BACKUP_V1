# User renames/moves a file or folder between runs and the file is then locked at its NEW path.
param($kind,$holds)
. C:\aam_lab\scripts\lib.ps1
foreach($h in $holds -split '\+'){
  foreach($what in 'renamefile','movefile','renamefolder'){
    $case="mv-$h-$what"; $src="E:\aam_lab\a\$kind-$case"; Reset-Dir $src; Reset-Dir (PhysFor $kind $case); $script:runNo=0
    Put "$src\work\held.txt" 'the held file v1'; Put "$src\work\sib.txt" 'sibling'; Put "$src\other\removed.txt" 'old'
    "=== $kind $h $what"
    Run-Nas $src (RootFor $kind $case) "$kind-$case"
    switch($what){
      'renamefile' { Rename-Item "$src\work\held.txt" 'held_new.txt'; $n="$src\work\held_new.txt" }
      'movefile'   { New-Item -ItemType Directory "$src\archive"|Out-Null; Move-Item "$src\work\held.txt" "$src\archive\held.txt"; $n="$src\archive\held.txt" }
      'renamefolder' { Rename-Item "$src\work" 'work2'; $n="$src\work2\held.txt" }
    }
    Remove-Item "$src\other\removed.txt"
    $r=Hold $h $n
    try{ Run-Nas $src (RootFor $kind $case) "$kind-$case"; Show-Dest $kind $case } finally{ & $r }
    "  -- released"
    Run-Nas $src (RootFor $kind $case) "$kind-$case"; Show-Dest $kind $case
  }
}
