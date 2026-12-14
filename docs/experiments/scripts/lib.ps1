# Common helpers: product NAS argv (v2/internal/rclone/argv.go BuildTransfer, mode SYNC), holders, listings.
$ErrorActionPreference='Stop'
$rc='C:\aam_lab\bin\rclone.exe'
$env:RCLONE_CONFIG='C:\aam_lab\none.conf'
$LocalRoot='F:\aam_lab\local'
$SmbRoot='\\localhost\aam_lab$\smb'
$SmbPhys='F:\aam_lab\smb'
function Put($p,$s){ [IO.Directory]::CreateDirectory((Split-Path $p))|Out-Null; [IO.File]::WriteAllText($p,$s) }
function RootFor($kind,$case){ if($kind -eq 'smb'){"$SmbRoot\$case"}else{"$LocalRoot\$case"} }
function PhysFor($kind,$case){ if($kind -eq 'smb'){"$SmbPhys\$case"}else{"$LocalRoot\$case"} }
function Reset-Dir($d){ if(Test-Path $d){ cmd /c "icacls `"$d`" /reset /t /c /q >nul 2>&1"; cmd /c "rmdir /s /q `"$d`"" }; New-Item -ItemType Directory -Force $d|Out-Null }
$script:runNo=0
function Run-Nas($src,$root,$tag,[string[]]$extra=@()){
  $script:runNo++
  $log="C:\aam_lab\out\log\$tag-$($script:runNo).jsonl"; New-Item -ItemType Directory -Force C:\aam_lab\out\log|Out-Null; Remove-Item $log -ea 0
  $a=@('sync',$src,"$root\FY26-27",'--max-delete','100','--max-duration','14366s','--cutoff-mode','SOFT','--check-first','--transfers','4','--track-renames','--delete-after','--create-empty-src-dirs','--backup-dir',"$root\_versions\run$($script:runNo)",'--use-json-log','--log-file',$log,'--log-level','INFO','--stats','1m','--stats-log-level','NOTICE','--retries','3','--retries-sleep','30s','--low-level-retries','10','--timeout','5m','--contimeout','60s','--modify-window','2s','--skip-links','--exclude','/.AAM_TARGET_MOUNTED','--ignore-case-sync','--checkers','4')+$extra
  $t=Get-Date
  $ErrorActionPreference='Continue'; & $rc @a 2>$null; $x=$LASTEXITCODE; $ErrorActionPreference='Stop'
  "  RUN$($script:runNo) exit=$x secs=$([int]((Get-Date)-$t).TotalSeconds)"
  Show-Log $log
}
function Show-Log($log){
  $seen=@{}
  Get-Content $log -Encoding UTF8 | %{ $j=$_|ConvertFrom-Json
    if($j.level -in 'error','warning','critical' -or $j.msg -match 'Moved|Renamed|Deleted|Copied|not deleting|being updated|Updated|Made directory'){
      $k="$($j.level)|$($j.object)|$($j.msg)" -replace 'Attempt \d/\d','Attempt n'
      if(-not $seen[$k]){$seen[$k]=0}; $seen[$k]++
      if($seen[$k] -eq 1){ "    log $($j.level) [$($j.object)] $(($j.msg -replace '\s+',' '))" } } }
}
function List-Tree($base){
  if(-not (Test-Path $base)){ "    (absent) $base"; return }
  Get-ChildItem -LiteralPath $base -Recurse -Force -File -ea SilentlyContinue | sort FullName | %{
    $c='<unreadable>'
    try{ $f=[IO.File]::Open($_.FullName,'Open','Read','ReadWrite,Delete'); try{ if($f.Length -le 80){$c=(New-Object IO.StreamReader($f)).ReadToEnd()}else{$c="<$($f.Length) bytes>"} } finally{$f.Close()} }catch{}
    "    {0} = {1}" -f $_.FullName.Substring($base.Length+1),$c }
}
function Show-Dest($kind,$case){ $p=PhysFor $kind $case; "   main:"; List-Tree "$p\FY26-27"; "   versions:"; List-Tree "$p\_versions" }
# returns a scriptblock that releases the hold
function Hold($type,$p){
  switch($type){
    'none'      { return {} }
    'excl'      { $h=[IO.File]::Open($p,'Open','ReadWrite','None'); return {$h.Close()}.GetNewClosure() }
    'shareR'    { $h=[IO.File]::Open($p,'Open','ReadWrite','Read'); return {$h.Close()}.GetNewClosure() }
    'shareRW'   { $h=[IO.File]::Open($p,'Open','ReadWrite','ReadWrite'); return {$h.Close()}.GetNewClosure() }
    'shareRWD'  { $h=[IO.File]::Open($p,'Open','ReadWrite','ReadWrite,Delete'); return {$h.Close()}.GetNewClosure() }
    'range'     { $h=[IO.File]::Open($p,'Open','ReadWrite','ReadWrite,Delete'); $h.Lock(0,2147483647); return {$h.Close()}.GetNewClosure() }
    'rangeNoDel'{ $h=[IO.File]::Open($p,'Open','ReadWrite','ReadWrite'); $h.Lock(0,2147483647); return {$h.Close()}.GetNewClosure() }
    'mmap'      { $h=[IO.File]::Open($p,'Open','ReadWrite','ReadWrite,Delete'); $m=[IO.MemoryMappedFiles.MemoryMappedFile]::CreateFromFile($h,[NullString]::Value,0,'ReadWrite',$null,'None',$false); $v=$m.CreateViewAccessor(); return {$v.Dispose();$m.Dispose();$h.Close()}.GetNewClosure() }
    'mmapClosed'{ $h=[IO.File]::Open($p,'Open','ReadWrite','ReadWrite,Delete'); $m=[IO.MemoryMappedFiles.MemoryMappedFile]::CreateFromFile($h,[NullString]::Value,0,'ReadWrite',$null,'None',$true); $v=$m.CreateViewAccessor(); $h.Close(); return {$v.Dispose();$m.Dispose()}.GetNewClosure() }
    'denyRead'  { icacls $p /deny '*S-1-1-0:(RD)' | Out-Null; return {icacls $p /remove:d '*S-1-1-0' | Out-Null}.GetNewClosure() }
    'denyAll'   { icacls $p /deny '*S-1-1-0:(F)' | Out-Null; return {icacls $p /remove:d '*S-1-1-0' | Out-Null}.GetNewClosure() }
  }
}
