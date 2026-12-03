# Common helpers for the rclone flag experiments (E1..E14). Runs as SYSTEM on the trial box.
$ErrorActionPreference='Continue'
$rc='C:\aam_lab\bin\rclone.exe'
$env:RCLONE_CONFIG='C:\aam_lab\none.conf'
$Share='\\localhost\aam_lab$'      # = F:\aam_lab (loopback SMB)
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
  $t=Get-Date; $ErrorActionPreference='Continue'; & $rc @a 2>$null; $x=$LASTEXITCODE; $ErrorActionPreference='Continue'
  [pscustomobject]@{exit=$x;secs=[math]::Round(((Get-Date)-$t).TotalSeconds,1);log=$log}
}
# Counts msg kinds in a JSON log, and how many 'Moved (server-side)' lines come before the first 'Copied' line.
function Sum-Log($log){
  $c=@{}; $movedBefore=-1; $moved=0; $errs=New-Object System.Collections.ArrayList; $lastStats=''
  foreach($l in [IO.File]::ReadLines($log)){
    if($l -match '"msg":"((?:[^"\\]|\\.)*)"'){ $m=$Matches[1]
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
Add-Type -TypeDefinition @'
using System; using System.Runtime.InteropServices; using System.Diagnostics;
public static class AamIo {
  [StructLayout(LayoutKind.Sequential)] public struct IO_COUNTERS { public ulong ReadOps, WriteOps, OtherOps, ReadBytes, WriteBytes, OtherBytes; }
  [DllImport("kernel32.dll")] static extern bool GetProcessIoCounters(IntPtr h, out IO_COUNTERS c);
  public static string Run(string exe, string args, out int exit, out double secs, out ulong rd, out ulong wr) {
    var sw = Stopwatch.StartNew();
    var psi = new ProcessStartInfo(exe, args) { UseShellExecute = false, CreateNoWindow = true, RedirectStandardError = true, RedirectStandardOutput = true };
    var p = Process.Start(psi); var h = p.Handle;
    var so = p.StandardOutput.ReadToEndAsync(); var se = p.StandardError.ReadToEndAsync();
    p.WaitForExit(); secs = sw.Elapsed.TotalSeconds; exit = p.ExitCode;
    IO_COUNTERS c; GetProcessIoCounters(h, out c); rd = c.ReadBytes; wr = c.WriteBytes;
    return so.Result + se.Result;
  }
}
'@
function Quote($s){ if($s -match '[\s"]' -or $s -eq ''){ '"'+($s -replace '"','\"')+'"' } else { $s } }
# Runs rclone and reports process IO counters (all file reads and writes incl. SMB loopback, both source and destination sides).
function Run-RcIO($log,[string[]]$a){
  Remove-Item $log -ea 0; $e=0;$s=0.0;$rd=[uint64]0;$wr=[uint64]0
  $out=[AamIo]::Run($rc,(($a|%{Quote $_}) -join ' '),[ref]$e,[ref]$s,[ref]$rd,[ref]$wr)
  [pscustomobject]@{exit=$e;secs=[math]::Round($s,1);readMB=[int]($rd/1MB);writeMB=[int]($wr/1MB);log=$log;out=$out}
}
function Blob($p,[int]$mb,[int]$seed){ [IO.Directory]::CreateDirectory((Split-Path $p))|Out-Null; $r=New-Object Random($seed); $b=New-Object byte[] (1MB); $f=[IO.File]::Create($p); for($i=0;$i -lt $mb;$i++){ $r.NextBytes($b); $f.Write($b,0,$b.Length) }; $f.Close() }
