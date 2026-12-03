# Folder ACLs, folder in use, destination ACL / backup-dir failures, exclude, continuous write, silent mmap write.
param($kind,$which)
. C:\aam_lab\scripts\lib.ps1
function New-Case($name){
  $script:case=$name; $script:src="E:\aam_lab\a\$kind-$name"; Reset-Dir $src; Reset-Dir (PhysFor $kind $name); $script:runNo=0
  $script:root=RootFor $kind $name; $script:phys=PhysFor $kind $name; $script:tag="$kind-$name"
  Put "$src\work\held.txt" 'old'; Put "$src\work\gone.txt" 'old gone'; Put "$src\other\plain.txt" 'old'; Put "$src\other\removed.txt" 'old'
  "=== $kind $name"; Run-Nas $src $root $tag
}
function Edit-Day(){ Put "$src\work\held.txt" 'edited today (held)'; Put "$src\work\new_held.txt" 'created today'; Remove-Item "$src\work\gone.txt"; Put "$src\other\plain.txt" 'edited today'; Remove-Item "$src\other\removed.txt" }
function Run-Show($extra=@()){ Run-Nas $src $root $tag $extra; Show-Dest $kind $case }
foreach($w in $which -split '\+'){
 switch($w){
  { $_ -in 'dirDenyList','dirDenyAll' } {
    New-Case $w; Edit-Day; $d="$src\work"; $right=if($w -eq 'dirDenyList'){'(RD)'}else{'(OI)(CI)(F)'}
    icacls $d /deny "*S-1-1-0:$right" | Out-Null
    try{ Run-Show } finally { icacls $d /remove:d '*S-1-1-0' | Out-Null }
    "  -- released"; Run-Show }
  'dirInUse' {
    New-Case $w; Edit-Day
    $p=Start-Process cmd.exe -ArgumentList '/c ping -n 600 127.0.0.1 >nul' -WorkingDirectory "$src\work" -PassThru -WindowStyle Hidden
    Start-Sleep 2
    "  rename of folder in use: " + $(try{ Rename-Item "$src\work" 'work_ren'; 'OK'; Rename-Item "$src\work_ren" 'work' }catch{ "FAIL $($_.Exception.Message)" })
    try{ Run-Show } finally { taskkill /pid $p.Id /t /f | Out-Null } }
  'exclude' {
    New-Case $w; Edit-Day
    $r1=Hold excl "$src\work\held.txt"
    try{ Run-Show @('--exclude','/work/held.txt') } finally { & $r1 }
    "  -- released, no exclude"; Run-Show }
  'excludeNew' {
    New-Case $w; Edit-Day
    $r1=Hold range "$src\work\held.txt"; $r2=Hold excl "$src\work\new_held.txt"
    try{ Run-Show @('--exclude','/work/held.txt','--exclude','/work/new_held.txt') } finally { & $r1; & $r2 } }
  { $_ -in 'verDenyWrite','verDenyAll','mainDenyCreate','verIsFile' } {
    New-Case $w; Edit-Day
    $ver="$phys\_versions"; New-Item -ItemType Directory -Force $ver | Out-Null
    $t=$ver; $right='(OI)(CI)(WD,AD)'
    if($w -eq 'verDenyAll'){$right='(OI)(CI)(F)'}
    if($w -eq 'mainDenyCreate'){$t="$phys\FY26-27\work"; $right='(WD)'}
    if($w -eq 'verIsFile'){ Remove-Item $ver; Put $ver 'x' } else { icacls $t /deny "*S-1-1-0:$right" | Out-Null }
    try{ Run-Nas $src $root $tag } finally { if($w -eq 'verIsFile'){Remove-Item $ver}else{ icacls $t /remove:d '*S-1-1-0' | Out-Null } }
    Show-Dest $kind $case
    "  -- fixed"; Run-Show }
  'midfail' {
    # large file, range lock near the END: the read fails after the transfer has started
    New-Case $w; $f="$src\work\big.bin"; $b=New-Object byte[] (64MB); [IO.File]::WriteAllBytes($f,$b); Run-Nas $src $root $tag
    $b[0]=1; [IO.File]::WriteAllBytes($f,$b)
    $h=[IO.File]::Open($f,'Open','ReadWrite','ReadWrite,Delete'); $h.Lock(60MB,1MB)
    try{ Run-Show } finally { $h.Close() }
    "  -- released"; Run-Show }
  'continuous' {
    New-Case $w; $f="$src\work\grow.bin"; [IO.File]::WriteAllBytes($f,(New-Object byte[] (20MB))); Run-Nas $src $root $tag
    [IO.File]::WriteAllBytes($f,(New-Object byte[] (21MB)))
    foreach($mode in 'append','overwrite-in-place'){
      $j=Start-Job -ArgumentList $f,$mode { param($f,$mode) $s=[IO.File]::Open($f,'Open','Write','ReadWrite,Delete'); $b=New-Object byte[] 65536; $i=0; while($true){ $i++; (New-Object Random $i).NextBytes($b); if($mode -eq 'append'){[void]$s.Seek(0,'End')}else{[void]$s.Seek(($i%100)*65536,'Begin')}; $s.Write($b,0,$b.Length); $s.Flush(); Start-Sleep -Milliseconds 50 } }
      Start-Sleep 5
      "  writer mode: $mode"
      try{ Run-Nas $src $root $tag @('--bwlimit','4M'); Show-Dest $kind $case } finally { Stop-Job $j; Remove-Job $j }
    }
    "  -- writer stopped"; Run-Show
    "  source hash=$((Get-FileHash $f).Hash) dest hash=$((Get-FileHash "$phys\FY26-27\work\grow.bin").Hash)" }
  { $_ -in 'silentMmap','silentWrite' } {
    New-Case $w; $f="$src\work\held.txt"
    $h=[IO.File]::Open($f,'Open','ReadWrite','ReadWrite,Delete'); $t0=(Get-Item $f).LastWriteTimeUtc
    if($w -eq 'silentMmap'){ $m=[IO.MemoryMappedFiles.MemoryMappedFile]::CreateFromFile($h,[NullString]::Value,0,'ReadWrite',$null,'None',$true); $v=$m.CreateViewAccessor(); $v.Write(0,[byte]78); $v.Write(1,[byte]69); $v.Write(2,[byte]87); $v.Flush() }
    else { Start-Sleep 5; $h.Write([Text.Encoding]::ASCII.GetBytes('NEW'),0,3); $h.Flush($true) }
    "  mtime before=$($t0.ToString('o')) after write (handle open)=$((Get-Item $f).LastWriteTimeUtc.ToString('o'))"
    Run-Show
    if($w -eq 'silentMmap'){ $v.Dispose(); $m.Dispose() }; $h.Close()
    "  -- closed; mtime=$((Get-Item $f).LastWriteTimeUtc.ToString('o'))"; Run-Show }
  'smbSrcHolder' {
    foreach($share in 'ReadWrite','None'){
      New-Case "smbsrc-$share"; Edit-Day
      $u="\\localhost\E$\aam_lab\a\$kind-smbsrc-$share\work\held.txt"
      $j=Start-Job -ArgumentList $u,$share { param($u,$s) $h=[IO.File]::Open($u,'Open','ReadWrite',$s); 'held'; Start-Sleep 600 }
      $n=0; while(-not (Receive-Job $j -Keep) -and $n -lt 30){Start-Sleep 1;$n++}
      "  holder via $u share=$share state=$(Receive-Job $j -Keep) $($j.State)"
      try{ Run-Show } finally { Stop-Job $j; Remove-Job $j }
    } }
  'backupPriv' {
    New-Case $w; $f="$src\work\held.txt"; icacls $f /deny '*S-1-1-0:(RD)' | Out-Null
    try{
      "  identity=$([Security.Principal.WindowsIdentity]::GetCurrent().Name)"
      "  plain read: " + (powershell -NoProfile -ExecutionPolicy Bypass -File C:\aam_lab\scripts\probe.ps1 read $f)
      New-Item -ItemType Directory -Force "$src-bk"|Out-Null
      robocopy "$src\work" "$src-bk" held.txt /B /R:0 /W:0 /NJH /NJS | Out-String
      "  robocopy /B exit=$LASTEXITCODE copied=$(Test-Path "$src-bk\held.txt")"
      Put "$src\other\plain.txt" 'x2'; (Get-Item $f).LastWriteTime=(Get-Date).AddMinutes(5)
      Run-Show
      "  --local-no-set-modtime n/a; whoami /priv:"; whoami /priv | Select-String 'SeBackup|SeRestore'
    } finally { icacls $f /remove:d '*S-1-1-0' | Out-Null; cmd /c "rmdir /s /q `"$src-bk`"" } }
 }
}
