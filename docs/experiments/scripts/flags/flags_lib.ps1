# Common helpers for the rclone flag experiments (E1..E14). Runs as SYSTEM on the trial box.
$ErrorActionPreference='Stop'
$rc='C:\aam_lab\bin\rclone.exe'
$env:RCLONE_CONFIG='C:\aam_lab\none.conf'
$Share='\localhost\aam_lab$'      # = F:\aam_lab (loopback SMB)
$Phys='F:\aam_lab'
New-Item -ItemType Directory -Force C:\aam_lab\out\log | Out-Null
function Now { (Get-Date).ToString('HH:mm:ss') }
function Reset-Dir($d){ if(Test-Path -LiteralPath $d){ cmd /c "rmdir /s /q `"$d`" >nul 2>&1"; if(Test-Path -LiteralPath $d){ $e='C:\aam_lab\empty'; New-Item -ItemType Directory -Force $e|Out-Null; robocopy $e $d /MIR /NFL /NDL /NJH /NJS /NP /R:0 /W:0 | Out-Null; cmd /c "rmdir /s /q `"$d`" >nul 2>&1" } }; New-Item -ItemType Directory -Force $d | Out-Null }
# Product NAS sync argv (git HEAD BuildTransfer, SYNC) with the decided changes: no --max-delete, no --modify-window, --retries 1 --retries-sleep 5s.
function NasArgs($src,$dst,$log,[string]$bk='',[int]$dur=14366,[switch]$NoCheckFirst,[int]$Backlog=0,[string]$Suffix='',[string]$Bw='',[string]$Track='hash',[switch]$NoIcs,[string[]]$Extra=@()){
  $a=@('sync',$src,$dst,'--max-duration',"${dur}s",'--cutoff-mode','SOFT')
  if(-not $NoCheckFirst){$a+='--check-first'}
  if($Backlog -gt 0){$a+=@('--max-backlog',"$Backlog")}
  $a+=@('--transfers','4')
  if($Track -ne 'none'){ $a+='--track-renames'; if($Track -ne 'hash'){ $a+=@('--track-renames-strategy',$Track) } }
  $a+=@('--delete-after','--create-empty-src-dirs')
  if($bk){$a+=@('--backup-dir',$bk)}
  if($Suffix){$a+=@('--suffix',$Suffix)}
  if($Bw){$a+=@('--bwlimit',$Bw)}
  $a+=@('--use-json-log','--log-file',$log,'--log-level','INFO','--stats','1m','--stats-log-level','NOTICE','--retries','1','--retries-sleep','5s','--low-level-retries','10','--timeout','5m','--contimeout','60s','--skip-links','--exclude','/.AAM_TARGET_MOUNTED')
  if(-not $NoIcs){$a+='--ignore-case-sync'}
  $a+=@('--checkers','4')
  return ($a+$Extra)
}
function Run-Rc($log,[string[]]$a){
  Remove-Item $log -ea 0
  $t=Get-Date; $ErrorActionPreference='Continue'; & $rc @a 2>$null; $x=$LASTEXITCODE; $ErrorActionPreference='Stop'
  [pscustomobject]@{exit=$x;secs=[math]::Round(((Get-Date)-$t).TotalSeconds,1);log=$log}
}
# Counts msg kinds in a JSON log, and how many 'Moved (server-side)' lines come before the first 'Copied' line.
function Sum-Log($log){
  $c=@{}; $movedBefore=-1; $moved=0; $errs=New-Object System.Collections.ArrayList; $lastStats=''
  foreach($l in [IO.File]::ReadLines($log)){
    if($l -match '"msg":"((?:[^"\]|\.)*)"'){ $m=$Matches[1]
      if($m -match '^Copied'){ $k=($m -replace '\s*\(.*$','' ); $k='Copied'; if($movedBefore -lt 0){$movedBefore=$moved} }
      elseif($m -match '^Moved \(server-side\)'){ $k='Moved (server-side)'; $moved++ }
      elseif($m -match '^Moved into backup dir'){ $k='Moved into backup dir' }
      elseif($m -match '^Deleted'){ $k='Deleted' }
      elseif($m -match '^Renamed|^Moved \(server-side\) to'){ $k='Renamed' }
      elseif($l -match '"level":"(error|critical)"'){ $k='ERR'; if($errs.Count -lt 6){[void]$errs.Add($m.Substring(0,[math]::Min(200,$m.Length)))} }
      else{ $k=$null }
      if($k){ $c[$k]=1+[int]$c[$k] }
    }
    if($l -match '"stats":'){ $lastStats=$l }
  }
  $o=[ordered]@{}; foreach($k in ($c.Keys|sort)){ $o[$k]=$c[$k] }
  $o['movedBeforeFirstCopied']=$movedBefore
  [pscustomobject]@{counts=$o;errors=$errs;stats=$lastStats}
}
function Fmt-Counts($s){ ($s.counts.GetEnumerator()|%{ "$($_.Key)=$($_.Value)" }) -join '  ' }
function Lsf($root,[string]$fmt='p',[string[]]$extra=@()){ & $rc lsf -R --files-only --format $fmt --separator '|' --config C:\aam_lab\none.conf @extra $root 2>$null }
