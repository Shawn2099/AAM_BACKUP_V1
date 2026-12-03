# End of the night window: --max-duration reached (SOFT / HARD) and rclone.exe killed, mid-transfer.
. C:\aam_lab\scripts\lib.ps1
# variant of a_window.ps1: --check-first removed from the product argv, SOFT only
$def=(Get-Command Run-Nas).Definition.Replace("'--check-first',","")
if($def -match 'check-first'){ throw 'check-first still present' }
Set-Item function:Run-Nas ([scriptblock]::Create($def))
function Blob($p,$mb,$v){ [IO.Directory]::CreateDirectory((Split-Path $p))|Out-Null; $c=New-Object byte[] (1MB); for($i=0;$i -lt $c.Length;$i++){$c[$i]=$v}; $f=[IO.File]::Create($p); for($i=0;$i -lt $mb;$i++){$f.Write($c,0,$c.Length)}; $f.Close() }
function State($phys){
  foreach($sub in 'FY26-27','_versions'){
    "   $sub :"
    if(Test-Path "$phys\$sub"){ [IO.Directory]::GetFiles("$phys\$sub",'*','AllDirectories') | sort | %{ $f=[IO.File]::OpenRead($_); $b=$f.ReadByte(); $len=$f.Length; $f.Close(); "     {0} size={1} v{2}" -f $_.Substring("$phys\$sub".Length+1),$len,$(if($len -ge 1MB){$b}else{[IO.File]::ReadAllText($_)}) } }
  }
}
foreach($kind in 'local','smb'){
 foreach($mode in 'SOFT'){
  $case="win2-$mode"; $src="E:\aam_lab\a\$kind-$case"; Reset-Dir $src; Reset-Dir (PhysFor $kind $case); $script:runNo=0; $root=RootFor $kind $case; $phys=PhysFor $kind $case
  1..8|%{ Blob "$src\big\g$_.bin" 40 1 }; 1..3|%{ Put "$src\small\s$_.txt" 'old' }; Put "$src\del\gone1.txt" 'bye'; Blob "$src\ren\r.bin" 2 7
  "=== $kind $mode"; Run-Nas $src $root "$kind-$case" | select -first 1
  1..8|%{ Blob "$src\big\g$_.bin" 40 2 }; 1..8|%{ (Get-Item "$src\big\g$_.bin").LastWriteTime=(Get-Date).AddSeconds(60) }
  1..3|%{ Put "$src\small\s$_.txt" 'changed' }; 1..2|%{ Put "$src\small\new$_.txt" 'new' }; Remove-Item "$src\del\gone1.txt"; Move-Item "$src\ren\r.bin" "$src\ren\r2.bin"
  if($mode -ne 'KILL'){
    Run-Nas $src $root "$kind-$case" @('--bwlimit','10M','--max-duration','12s','--cutoff-mode',$mode)
  } else {
    $log="C:\aam_lab\out\log\$kind-$case-kill.jsonl"; Remove-Item $log -ea 0
    $a="sync $src `"$root\FY26-27`" --max-delete 100 --max-duration 14366s --cutoff-mode SOFT --check-first --transfers 4 --track-renames --delete-after --create-empty-src-dirs --backup-dir `"$root\_versions\run2`" --use-json-log --log-file $log --log-level INFO --retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s --modify-window 2s --skip-links --exclude /.AAM_TARGET_MOUNTED --ignore-case-sync --checkers 4 --bwlimit 10M"
    $p=Start-Process $rc -ArgumentList $a -PassThru -WindowStyle Hidden; Start-Sleep 12; taskkill /pid $p.Id /f | Out-Null; Start-Sleep 3; "  rclone killed at 12 s"; $script:runNo=2
  }
  State $phys
  "  -- one normal rerun"; Run-Nas $src $root "$kind-$case" | select -first 1
  $bad=@(); [IO.Directory]::GetFiles($src,'*','AllDirectories') | %{ $r=$_.Substring($src.Length+1); $d="$phys\FY26-27\$r"; if(-not (Test-Path $d) -or (Get-FileHash $d).Hash -ne (Get-FileHash $_).Hash){$bad+=$r} }
  $extra=@([IO.Directory]::GetFiles("$phys\FY26-27",'*','AllDirectories') | ?{ -not (Test-Path ($src+$_.Substring("$phys\FY26-27".Length))) } | %{ Split-Path $_ -Leaf })
  "  after rerun: source files missing or different in main=$($bad.Count) $($bad -join ',') ; extra files in main=$($extra.Count) $($extra -join ',')"
  State $phys | ?{ $_ -match 'partial|_versions|run' }
 }
}
