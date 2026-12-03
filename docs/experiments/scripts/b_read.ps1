# B2: rclone sync/check from a snapshot, through mklink /d and directly by GLOBALROOT path.
. C:\aam_lab\scripts\lib.ps1
. C:\aam_lab\scripts\b_lib.ps1
$src='E:\aam_lab\vss\src'
Put "$src\held\excl.txt" 'snapshot-time content of excl.txt'
$hx=[IO.File]::Open("$src\held\excl.txt",'Open','ReadWrite','None')
$hr=[IO.File]::Open("$src\held\range.dat",'Open','ReadWrite','ReadWrite,Delete'); $hr.Lock(0,2147483647)
icacls "$src\held\denied.txt" /deny '*S-1-1-0:(RD)' | Out-Null
$s=$null
try{
  $s=New-Snap; "snapshot rv=$($s.rv) create_ms=$($s.ms) dev=$($s.dev)"; Show-Vss
  Put "$src\held\later_modified.txt" 'CHANGED AFTER SNAPSHOT'; Remove-Item "$src\held\later_deleted.txt"; Put "$src\held\later_new.txt" 'created after snapshot'
  $link='C:\aam_lab\snaplink'; if(Test-Path $link){cmd /c "rmdir $link"}
  cmd /c "mklink /d $link $($s.dev)\"
  $modes=[ordered]@{ 'link-subfolder'="$link\aam_lab\vss\src"; 'direct-globalroot'="$($s.dev)\aam_lab\vss\src" }
  # a link whose target IS the source folder: tests --skip-links on a root that is itself a link
  $link2='C:\aam_lab\snaplink_src'; if(Test-Path $link2){cmd /c "rmdir $link2"}; cmd /c "mklink /d $link2 $($s.dev)\aam_lab\vss\src"
  $modes['link-is-root']=$link2
  foreach($m in $modes.Keys){
    $case="vss-$m"; Reset-Dir (PhysFor smb $case); $script:runNo=0; $root=RootFor smb $case
    "=== $m src=$($modes[$m])"
    Run-Nas $modes[$m] $root $case
    $p=(PhysFor smb $case)+'\FY26-27'
    if(Test-Path $p){
      "  dest size: $(& $rc size --json $p)"
      Get-ChildItem "$p\held" -ea 0 | %{ "    held\$($_.Name) = $([IO.File]::ReadAllText($_.FullName))" }
    } else { "  dest absent" }
    $diff="C:\aam_lab\out\log\$case-diff.txt"; $log="C:\aam_lab\out\log\$case-check.jsonl"; Remove-Item $log,$diff -ea 0
    $t=Get-Date; $ErrorActionPreference='Continue'
    & $rc check $modes[$m] "$root\FY26-27" --combined $diff --use-json-log --log-file $log --log-level INFO --stats 1m --stats-log-level NOTICE --retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s --modify-window 2s --skip-links --exclude /.AAM_TARGET_MOUNTED --ignore-case-sync --checkers 4 2>$null
    "  check(audit flags) exit=$LASTEXITCODE secs=$([int]((Get-Date)-$t).TotalSeconds)"; $ErrorActionPreference='Stop'
    if(Test-Path $diff){ Get-Content $diff | Group-Object {$_.Substring(0,1)} | %{ "    diff '$($_.Name)' count=$($_.Count)" } }
    Show-Log $log
  }
  "shadow storage after reads:"; Show-Vss
}finally{
  $hx.Close(); $hr.Close(); icacls "$src\held\denied.txt" /remove:d '*S-1-1-0' | Out-Null
  foreach($l in 'C:\aam_lab\snaplink','C:\aam_lab\snaplink_src'){ if(Test-Path $l){cmd /c "rmdir $l"} }
  if($s.id){ Remove-Snap $s.id }
  Remove-Item "$src\held\later_new.txt" -ea 0; Put "$src\held\later_deleted.txt" 'snapshot-time content of later_deleted.txt'
}
Show-Vss
