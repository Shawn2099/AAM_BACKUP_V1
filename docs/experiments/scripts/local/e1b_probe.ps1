# E1b: classify each error object by trying to read it at the source (helper part copied from e1_skip.ps1).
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

function Probe-Source($fx,$log){
  # Candidate classification: try to read the error's object at the SOURCE (open with full sharing, read 1 byte). Directories: list.
  foreach($j in (Err-Lines $log)){
    if($j.level -ne 'error' -or -not $j.object -or $j.objectType -eq '*local.Fs'){continue}
    $p=$fx.Src+'\'+($j.object -replace '/','\')
    $res='source readable'
    if(Test-Path -LiteralPath $p -PathType Container){ try{ [void][IO.Directory]::GetFileSystemEntries($p) }catch{ $res='SOURCE UNREADABLE (list failed)' } }
    elseif(-not (Test-Path -LiteralPath $p)){ $res='source path missing' }
    else{ try{ $f=[IO.File]::Open($p,'Open','Read','ReadWrite,Delete'); try{ $b=New-Object byte[] 1; [void]$f.Read($b,0,1) } finally{$f.Close()} }catch{ $res='SOURCE UNREADABLE (read failed)' } }
    $m=($j.msg -replace '\s+',' '); $m=$m.Substring(0,[math]::Min(60,$m.Length))
    "    {0,-26} {1,-62} -> {2}" -f $j.object,$m,$res
  }
}
"##### E1b probe: classify each error object by reading it at the source, right after the run (holds still active)"
$fx=New-Fixture 'pmain'; $fx|Add-Member Name 'e1bmain'; Seed $fx; Change $fx
$rel=@(); $rel+=Hold excl "$($fx.Src)\work\locked excl.txt"; $rel+=Hold range "$($fx.Src)\work\range.dat"; $rel+=Hold denyRead "$($fx.Src)\work\denied.txt"; $rel+=Hold denyList "$($fx.Src)\shut"
try{ $r=Invoke-Sync 'e1b_main' $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1 -Extra @('--retries-sleep','1s'); "  case: real source errors (exit $($r.Exit), $($r.Secs) s)"; Probe-Source $fx $r.Log } finally { $rel|%{ & $_ } }
foreach($h in 'excl','shareR'){
  $fx=New-Fixture "pa$h"; $fx|Add-Member Name "e1ba$h"; Seed $fx; Change $fx
  $r1=Hold $h "$($fx.Main)\dst\over.txt"; $r2=Hold $h "$($fx.Main)\dst\del.txt"
  try{ $r=Invoke-Sync "e1b_a_$h" $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1 -Extra @('--retries-sleep','1s'); "  case: (a) destination held ($h) (exit $($r.Exit))"; Probe-Source $fx $r.Log } finally { & $r1; & $r2 }
}
$fx=New-Fixture 'pd'; $fx|Add-Member Name 'e1bd'; Seed $fx; Change $fx
Put "$($fx.Src)\toplevel.txt" 'v1'; Invoke-Sync 'e1b_d_seed2' $fx.Src $fx.Main "$($fx.Ver)\s0b" | Out-Null; Put "$($fx.Src)\toplevel.txt" 'version two'; Put "$($fx.Src)\newtop.txt" 'new'
$r1=Hold denyCreate $fx.Main
try{ $r=Invoke-Sync 'e1b_d' $fx.Src $fx.Main "$($fx.Ver)\s1" 'nas' 1 -Extra @('--retries-sleep','1s'); "  case: (d) destination main denies creation (exit $($r.Exit))"; Probe-Source $fx $r.Log } finally { & $r1 }
