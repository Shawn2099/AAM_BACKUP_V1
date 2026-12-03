# B3: delete OUR snapshot before / during a sync that reads it. Destination pre-populated, --backup-dir as the product.
. C:\aam_lab\scripts\lib.ps1
. C:\aam_lab\scripts\b_lib.ps1
$src='E:\aam_lab\lost\src'; $base='F:\aam_lab\lost_base'; $case='lost'
Reset-Dir $src; Reset-Dir $base; Reset-Dir (PhysFor smb $case)
$rnd=New-Object Random 3; $b=New-Object byte[] 600
for($i=0;$i -lt 30000;$i++){ if($i%300 -eq 0){$d="$src\d$([int]($i/300))"; [IO.Directory]::CreateDirectory($d)|Out-Null}; $rnd.NextBytes($b); [IO.File]::WriteAllBytes("$d\f$i.bin",$b) }
$big=New-Object byte[] (20MB); [IO.Directory]::CreateDirectory("$src\zbig")|Out-Null; 1..10|%{ $rnd.NextBytes($big); [IO.File]::WriteAllBytes("$src\zbig\b$_.bin",$big) }
$ErrorActionPreference='Continue'; & $rc copy $src $base --transfers 8 2>$null; $ErrorActionPreference='Stop'
# the day's changes: 40 deletions (below --max-delete 100), 300 edits, 10 big edits
0..39|%{ Remove-Item "$src\d$($_*2)\f$($_*600+5).bin" }
0..299|%{ $n=$_*97+7; $f="$src\d$([int][math]::Floor($n/300))\f$n.bin"; if(Test-Path $f){ [IO.File]::WriteAllText($f,('edited'*50)) } }
1..10|%{ $rnd.NextBytes($big); [IO.File]::WriteAllBytes("$src\zbig\b$_.bin",$big) }
$p=(PhysFor smb $case); $main="$p\FY26-27"
function Rel($root){ if(Test-Path $root){ [IO.Directory]::GetFiles($root,'*','AllDirectories') | %{ $_.Substring($root.Length+1) } } }
$baseFiles=@(Rel $base)
"baseline files=$($baseFiles.Count) source files=$(@(Rel $src).Count)"
$n=0
function Trial($name,$pathKind,$when,[string[]]$extra=@()){
  $script:n++
  robocopy $base $main /MIR /NJH /NJS /NFL /NDL /NP /R:1 /W:1 | Out-Null
  if(Test-Path "$p\_versions"){ cmd /c "rmdir /s /q `"$p\_versions`"" }
  $s=New-Snap; $link='C:\aam_lab\snaplink'; if(Test-Path $link){cmd /c "rmdir $link"}
  if($pathKind -eq 'link'){ cmd /c "mklink /d $link $($s.dev)\" | Out-Null; $from="$link\aam_lab\lost\src" } else { $from="$($s.dev)\aam_lab\lost\src" }
  $log="C:\aam_lab\out\log\lost-$($script:n).jsonl"; Remove-Item $log -ea 0
  $a="sync $from `"$(RootFor smb $case)\FY26-27`" --max-delete 100 --max-duration 14366s --cutoff-mode SOFT --check-first --transfers 4 --track-renames --delete-after --create-empty-src-dirs --backup-dir `"$(RootFor smb $case)\_versions\run1`" --use-json-log --log-file $log --log-level INFO --stats 1m --stats-log-level NOTICE --retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s --modify-window 2s --skip-links --exclude /.AAM_TARGET_MOUNTED --ignore-case-sync --checkers 4 $($extra -join ' ')"
  if($when -eq 'before'){ [void](Remove-Snap $s.id) }
  $t=Get-Date
  $proc=Start-Process $rc -ArgumentList $a -PassThru -WindowStyle Hidden; $h=$proc.Handle
  $killedAt='-'
  if($when -ne 'before' -and $when -ne 'never'){
    if($when -match '^t[0-9]'){ Start-Sleep -Milliseconds ([int]$when.Substring(1)) }
    elseif($when -eq 'transfer'){ while(-not $proc.HasExited -and -not (Test-Path "$p\_versions\run1\zbig")){ Start-Sleep -Milliseconds 200 }; Start-Sleep 3 }
    $state=if($proc.HasExited){'AFTER rclone had exited'}else{'while rclone running'}
    [void](Remove-Snap $s.id); $killedAt="$([int]((Get-Date)-$t).TotalMilliseconds)ms $state"
  }
  $proc.WaitForExit(); $x=$proc.ExitCode
  if($when -eq 'never'){ [void](Remove-Snap $s.id) }
  if(Test-Path $link){cmd /c "rmdir $link"}
  $m=@{}; foreach($f in Rel $main){$m[$f]=(Get-Item -LiteralPath "$main\$f").Length}
  $v=@{}; foreach($f in Rel "$p\_versions\run1"){$v[$f]=1}
  $lost=@($baseFiles | ?{ -not $m.ContainsKey($_) -and -not $v.ContainsKey($_) })
  $gone=@($baseFiles | ?{ -not $m.ContainsKey($_) })
  "=== $name path=$pathKind delete=$when : exit=$x secs=$([int]((Get-Date)-$t).TotalSeconds) snapshotDeletedAt=$killedAt"
  "  main=$($m.Count) versions=$($v.Count) baselineMissingFromMain=$($gone.Count) baselineMissingFromBOTH=$($lost.Count)"
  if($gone.Count){ "  missing from main, e.g.: $(($gone|select -first 6) -join ', ')" }
  $msgs=@{}; Get-Content $log -ea 0 | %{ $j=$_|ConvertFrom-Json; if($j.level -in 'error','critical' -or $j.msg -match 'not deleting|Failed to|max-delete|being updated'){ $k="$($j.level): "+($j.msg -replace '\\\?\\S+|\S*GLOBALROOT\S*|//\S+|[a-z]\d+\f\d+\.bin|\d{3,}','#'); if($j.object){$k+=''}; $msgs[$k]++ } }
  $msgs.GetEnumerator() | sort Value -desc | select -first 9 | %{ "    {0}x {1}" -f $_.Value,($_.Key.Substring(0,[Math]::Min(260,$_.Key.Length))) }
}
try{
  Trial 'control' link never
  Trial 'before-start' link before
  Trial 'before-start' direct before
  foreach($ms in 300,800,1500,2500,4000){ Trial "during-listing/checking" link "t$ms" }
  foreach($ms in 800,2500){ Trial "during-listing/checking" direct "t$ms" }
  Trial 'during-transfer' link transfer @('--bwlimit','8M')
  Trial 'during-transfer' direct transfer @('--bwlimit','8M')
}finally{ Get-Content $ledger | ?{$_ -match ' E:'} | %{ $id=($_ -split ' ')[0]; if(Get-WmiObject Win32_ShadowCopy -Filter "ID='$id'"){ "leftover: $(Remove-Snap $id)" } }; if(Test-Path 'C:\aam_lab\snaplink'){cmd /c "rmdir C:\aam_lab\snaplink"} }
