# Local rclone lab helpers. Product argv: v2/internal/rclone/argv.go BuildTransfer (SYNC), minus --max-delete.
# Dot-source this file. $Lab defaults to the scratchpad lab folder; override with $env:AAM_LAB.
$ErrorActionPreference='Stop'
$Lab = if($env:AAM_LAB){$env:AAM_LAB}else{'C:\Users\malliath\AppData\Local\Temp\claude\375bbbc63af10e62\c20f8171-b6b5-48bd-b5ed-7db6258e4edc\scratchpad\rclone_lab'}
$rc  = 'C:\Users\malliath\Desktop\aam_rclone_go\v2\third_party\rclone\v1.76.0\rclone.exe'
New-Item -ItemType Directory -Force "$Lab\logs" | Out-Null
if(-not (Test-Path "$Lab\none.conf")){ Set-Content "$Lab\none.conf" '' }
$env:RCLONE_CONFIG = "$Lab\none.conf"
$script:runNo = 0

function Put($p,$s){ [IO.Directory]::CreateDirectory((Split-Path $p))|Out-Null; [IO.File]::WriteAllText($p,$s,(New-Object Text.UTF8Encoding($false))) }
function Reset-Dir($d){
  if(Test-Path $d){ cmd /c "icacls `"$d`" /reset /t /c /q >nul 2>&1"; cmd /c "rmdir /s /q `"$d`"" }
  New-Item -ItemType Directory -Force $d | Out-Null
}
function Hold($type,$p){
  switch($type){
    'excl'     { $h=[IO.File]::Open($p,'Open','ReadWrite','None'); return {$h.Close()}.GetNewClosure() }
    'shareR'   { $h=[IO.File]::Open($p,'Open','ReadWrite','Read'); return {$h.Close()}.GetNewClosure() }
    'range'    { $h=[IO.File]::Open($p,'Open','ReadWrite','ReadWrite,Delete'); $h.Lock(0,2147483647); return {$h.Close()}.GetNewClosure() }
    'denyRead' { icacls $p /deny '*S-1-1-0:(RD)' | Out-Null; return {icacls $p /remove:d '*S-1-1-0' | Out-Null}.GetNewClosure() }
    'denyList' { icacls $p /deny '*S-1-1-0:(RD)' | Out-Null; return {icacls $p /remove:d '*S-1-1-0' | Out-Null}.GetNewClosure() }
    'denyCreate'{ icacls $p /deny '*S-1-1-0:(WD,AD)' | Out-Null; return {icacls $p /remove:d '*S-1-1-0' | Out-Null}.GetNewClosure() }
  }
}

# Product transfer argv (BuildTransfer). Flavor nas: --backup-dir, --track-renames, --delete-after. Flavor cloud: gcs flags, no backup dir, no --track-renames.
# $ModWin '' omits --modify-window (E3). Later duplicate flags in $Extra win in rclone.
function Build-Args($Flavor,$Src,$Dst,$LogFile,$Versions,[int]$Retries,[string]$MaxDur,[string]$Bw,[string]$ModWin,[string[]]$Extra){
  $a=@('sync',$Src,$Dst,'--max-duration',$MaxDur,'--cutoff-mode','SOFT','--check-first')
  if($Flavor -eq 'cloud'){ $a+=@('--transfers','4','--gcs-no-check-bucket','--gcs-storage-class','STANDARD','--buffer-size','64M') }
  else { $a+=@('--transfers','4','--track-renames','--delete-after','--create-empty-src-dirs','--backup-dir',$Versions) }
  if($Bw){ $a+=@('--bwlimit',$Bw) }
  $a+=@('--use-json-log','--log-file',$LogFile,'--log-level','INFO')
  $a+=@('--stats','1m','--stats-log-level','NOTICE')
  $a+=@('--retries',"$Retries",'--retries-sleep','30s','--low-level-retries','10','--timeout','5m','--contimeout','60s')
  if($ModWin){ $a+=@('--modify-window',$ModWin) }
  $a+=@('--skip-links','--exclude','/.AAM_TARGET_MOUNTED')
  if($Flavor -eq 'cloud'){ $a+=@('--fast-list','--checkers','8') } else { $a+=@('--ignore-case-sync','--checkers','4') }
  return ($a+$Extra)
}
function Invoke-Sync([string]$Tag,[string]$Src,[string]$Dst,[string]$Versions='',[string]$Flavor='nas',[int]$Retries=1,[string]$MaxDur='14366s',[string]$Bw='',[string]$ModWin='2s',[string[]]$Extra=@()){
  $script:runNo++
  $log="$Lab\logs\$Tag.jsonl"; Remove-Item $log -ea 0
  $a=Build-Args $Flavor $Src $Dst $log $Versions $Retries $MaxDur $Bw $ModWin $Extra
  $t=Get-Date
  $ErrorActionPreference='Continue'; & $rc @a 2>$null; $x=$LASTEXITCODE; $ErrorActionPreference='Stop'
  [pscustomobject]@{Tag=$Tag;Exit=$x;Secs=[math]::Round(((Get-Date)-$t).TotalSeconds,2);Log=$log;Args=($a -join ' ')}
}
function Read-Log($log){ Get-Content $log -Encoding UTF8 | %{ $_ | ConvertFrom-Json } }
function Err-Lines($log){ Read-Log $log | ?{ $_.level -in 'error','warning','critical' } }
function Show-Errors($log,[switch]$Dedup){
  $seen=@{}
  foreach($j in (Err-Lines $log)){
    $k="$($j.level)|$($j.object)|$($j.msg)" -replace 'Attempt \d+/\d+','Attempt n'
    if($Dedup){ if($seen[$k]){$seen[$k]++;continue}; $seen[$k]=1 }
    "    [{0}] object='{1}' objectType='{2}' source='{3}'`n        msg: {4}" -f $j.level,$j.object,$j.objectType,$j.source,($j.msg -replace '\s+',' ')
  }
}
function Final-Stats($log){ $s=Read-Log $log | ?{ $_.stats } | select -last 1; if($s){ $s.stats } }
function Tree($base){
  if(-not (Test-Path $base)){ return @() }
  Get-ChildItem -LiteralPath $base -Recurse -Force -File -ea SilentlyContinue | sort FullName | %{
    $c='<unreadable>'
    try{ $f=[IO.File]::Open($_.FullName,'Open','Read','ReadWrite,Delete'); try{ $c=(New-Object IO.StreamReader($f)).ReadToEnd(); if($c.Length -gt 40){$c="<$($c.Length) chars>"} } finally{$f.Close()} }catch{}
    "{0} = {1}" -f $_.FullName.Substring($base.Length+1),$c }
}
function Esc($s){ [regex]::Replace($s,'[\*\?\[\]\{\}]',{ param($m) '\'+$m.Value }) }
