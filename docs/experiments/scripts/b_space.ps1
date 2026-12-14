# Space and failure tests on two throw-away VHD volumes (T:, U:) so no real volume is ever filled.
. C:\aam_lab\scripts\lib.ps1
. C:\aam_lab\scripts\b_lib.ps1
$ErrorActionPreference='Continue'
function Dp($lines){ Set-Content C:\aam_lab\out\dp.txt -Encoding ascii -Value $lines; diskpart /s C:\aam_lab\out\dp.txt | Out-Null; "diskpart exit=$LASTEXITCODE" }
function Mk($l,$mb){ New-Item -ItemType Directory -Force C:\aam_lab\vhd|Out-Null; $f="C:\aam_lab\vhd\aam_lab_$l.vhdx"; if(Test-Path "$($l):\"){ throw "letter $l in use" }; Dp @("create vdisk file=$f maximum=$mb type=expandable","select vdisk file=$f","attach vdisk","create partition primary","format fs=ntfs quick label=aam_lab_$l","assign letter=$l") }
function Free($l){ [math]::Round((New-Object IO.DriveInfo "$($l):").AvailableFreeSpace/1MB) }
function Fill($path,$mb){ $c=New-Object byte[] (1MB); (New-Object Random).NextBytes($c); $f=[IO.File]::Create($path); try{ for($i=0;$i -lt $mb;$i++){ $f.Write($c,0,$c.Length) } }catch{ "    write stopped at $i MB: $($_.Exception.InnerException.Message)" }finally{ try{$f.Close()}catch{} } }
function Over($path){ $c=New-Object byte[] (1MB); (New-Object Random).NextBytes($c); $f=[IO.File]::Open($path,'Open','Write','ReadWrite'); $n=[int]($f.Length/1MB); for($i=0;$i -lt $n;$i++){$f.Write($c,0,$c.Length)}; $f.Flush($true); $f.Close() }
function Mine($vol){ $g=(Get-CimInstance Win32_Volume -Filter "DriveLetter='$vol'").DeviceID; @(Get-WmiObject Win32_ShadowCopy | ?{$_.VolumeName -eq $g}) }
function Drop($vol){ Mine $vol | %{ [void](Remove-Snap $_.ID) }; vssadmin delete shadowstorage /for=$vol /on=$vol 2>&1 | Out-Null; vssadmin delete shadowstorage /for=$vol /on=U: 2>&1 | Out-Null }
function Events($since){ Get-WinEvent -FilterHashtable @{LogName='System';StartTime=$since} -ea 0 | ?{$_.ProviderName -match 'volsnap'} | sort TimeCreated | %{ "    event $($_.Id) $($_.TimeCreated.ToString('HH:mm:ss')) $(($_.Message -replace '\s+',' '))" } }
try{
Mk T 3072; Mk U 2048
"T free=$(Free T)MB U free=$(Free U)MB"
"##### S1 free space needed at creation (T: 3 GB volume)"
foreach($leave in 0,20,100,250,320,700){
  Remove-Item T:\fill.bin -ea 0; $now=Free T; if($now -gt $leave){ Fill T:\fill.bin ($now-$leave) }
  if($leave -eq 0){ try{ $x=[IO.File]::Create('T:\fill2.bin'); try{ while($true){$x.Write((New-Object byte[] 65536),0,65536)} }catch{}; $x.Close() }catch{} }
  $f=Free T; $s=New-Snap 'T:\'; "  free=${f}MB -> WMI create rv=$($s.rv)"; if($s.id){ Show-Vss }; Drop T:; Remove-Item T:\fill2.bin -ea 0
}
Remove-Item T:\fill.bin -ea 0
"##### S2 explicit cap"
foreach($m in '100MB','300MB','320MB'){ $o=vssadmin add shadowstorage /for=T: /on=T: /maxsize=$m 2>&1; "  add maxsize=$m exit=$LASTEXITCODE : $(($o|?{$_}|select -last 1))"; if($LASTEXITCODE -eq 0){ $s=New-Snap 'T:\'; "  create rv=$($s.rv)"; Show-Vss }; Drop T: }
"##### S3 cap exceeded while rclone reads the snapshot"
$case='capped'; $dest="$LocalRoot\$case"; Reset-Dir $dest; New-Item -ItemType Directory T:\src|Out-Null
1..20|%{ Fill "T:\src\f$_.bin" 40 }; 1..20|%{ [IO.File]::WriteAllText("T:\src\small$_.txt","v1 $_") }
& $rc copy T:\src "$dest\FY26-27" 2>$null
1..10|%{ Remove-Item "T:\src\small$_.txt" }; 1..20|%{ Over "T:\src\f$_.bin" }
$base=@([IO.Directory]::GetFiles("$dest\FY26-27")|%{Split-Path $_ -Leaf})
vssadmin add shadowstorage /for=T: /on=T: /maxsize=320MB | Out-Null
$since=Get-Date; $s=New-Snap 'T:\'; "  create rv=$($s.rv)"
$log='C:\aam_lab\out\log\capped.jsonl'; Remove-Item $log -ea 0
$a="sync $($s.dev)\src $dest\FY26-27 --max-delete 100 --max-duration 14366s --cutoff-mode SOFT --check-first --transfers 4 --track-renames --delete-after --create-empty-src-dirs --backup-dir $dest\_versions\run1 --use-json-log --log-file $log --log-level INFO --stats 1m --stats-log-level NOTICE --retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s --modify-window 2s --skip-links --exclude /.AAM_TARGET_MOUNTED --ignore-case-sync --checkers 4 --bwlimit 10M"
$p=Start-Process $rc -ArgumentList $a -PassThru -WindowStyle Hidden; $h=$p.Handle
Start-Sleep 5
1..12|%{ Over "T:\src\f$_.bin" }
"  after overwriting 480 MB: shadows on T = $((Mine T:).Count) rclone running=$(-not $p.HasExited)"
$p.WaitForExit(); "  rclone exit=$($p.ExitCode)"
$main=@([IO.Directory]::GetFiles("$dest\FY26-27")|%{Split-Path $_ -Leaf}); $ver=@(); if(Test-Path "$dest\_versions\run1"){ $ver=@([IO.Directory]::GetFiles("$dest\_versions\run1")|%{Split-Path $_ -Leaf}) }
"  baseline=$($base.Count) main=$($main.Count) versions=$($ver.Count) missingFromMain=$(@($base|?{$main -notcontains $_}).Count) missingFromBoth=$(@($base|?{$main -notcontains $_ -and $ver -notcontains $_}).Count)"
"  missing from main: $((@($base|?{$main -notcontains $_})) -join ', ')"
Get-Content $log | %{ $j=$_|ConvertFrom-Json; if($j.level -eq 'error' -or $j.msg -match 'not deleting|Failed to|being updated'){ "    log $($j.level) [$($j.object)] $($j.msg)" } } | select -first 12
Events $since
Drop T:; Remove-Item T:\src -Recurse -Force
"##### S4 which of two snapshots is dropped"
Fill T:\data.bin 800
vssadmin add shadowstorage /for=T: /on=T: /maxsize=400MB | Out-Null
$since=Get-Date; $s1=New-Snap 'T:\'; Start-Sleep 2; Fill T:\other.bin 5; $s2=New-Snap 'T:\'; "  s1=$($s1.id) s2=$($s2.id)"
$c=New-Object byte[] (1MB)
$f=[IO.File]::Open('T:\data.bin','Open','Write','ReadWrite'); $step=0
foreach($upto in 150,300,450,600,800){ while($step -lt $upto){ (New-Object Random $step).NextBytes($c); $f.Write($c,0,$c.Length); $step++ }; $f.Flush($true); Start-Sleep 3; "  after overwriting ${upto}MB present: $(((Mine T:)|%{ if($_.ID -eq $s1.id){'s1(older)'}else{'s2(newer)'} }) -join ',')" }
$f.Close(); Events $since; Drop T:; Remove-Item T:\data.bin,T:\other.bin
"##### S5 shadow storage on another volume"
$o=vssadmin add shadowstorage /for=T: /on=U: /maxsize=1GB 2>&1; "  add T on U exit=$LASTEXITCODE $($o|?{$_}|select -last 1)"
Fill T:\data.bin 300; $s=New-Snap 'T:\'; Over T:\data.bin; Start-Sleep 3; "  create rv=$($s.rv)"; Show-Vss; "  T free=$(Free T) U free=$(Free U)"; Drop T:; "after delete:"; Show-Vss
"##### S6 concurrent creation requests"
$jobs=1..4|%{ Start-Job { $r=([wmiclass]'root\cimv2:Win32_ShadowCopy').Create('T:\','ClientAccessible'); "$($r.ReturnValue) $($r.ShadowID)" } }
$res=$jobs|Wait-Job|Receive-Job; $jobs|Remove-Job
$res|%{ "  concurrent same volume: rv id = $_"; $id=($_ -split ' ')[1]; if($id){ Add-Content $ledger "$id T: concurrent" } }
Drop T:
"##### S7 creator process killed, snapshot left behind"
$child=Start-Process powershell -ArgumentList '-NoProfile -Command "$r=([wmiclass]''root\cimv2:Win32_ShadowCopy'').Create(''T:\'',''ClientAccessible''); Set-Content C:\aam_lab\out\orphan.txt $r.ShadowID; Start-Sleep 600"' -PassThru -WindowStyle Hidden
$i=0; while(-not (Test-Path C:\aam_lab\out\orphan.txt) -and $i -lt 60){Start-Sleep 1;$i++}
Stop-Process -Id $child.Id -Force; Start-Sleep 3
$oid=(Get-Content C:\aam_lab\out\orphan.txt).Trim(); Add-Content $ledger "$oid T: orphan"
"  after kill: shadows on T=$((Mine T:).Count) recorded id=$oid present=$([bool](Mine T:|?{$_.ID -eq $oid}))"
Mine T: | select ID,InstallDate,ClientAccessible,Persistent,OriginatingMachine,ServiceMachine,ProviderID | fl | Out-String
[void](Remove-Snap $oid); Remove-Item C:\aam_lab\out\orphan.txt; Drop T:
"##### S8 VSS service disabled"
$svc=Get-CimInstance Win32_Service -Filter "Name='VSS'"; "  original StartMode=$($svc.StartMode) State=$($svc.State)"
try{
  if($svc.State -eq 'Running'){ Stop-Service VSS -ea 0 }
  sc.exe config VSS start= disabled | Out-Null
  $s=New-Snap 'T:\'; "  disabled: WMI create rv=$($s.rv)"; if($s.id){[void](Remove-Snap $s.id)}
  $o=vssadmin create shadow /for=T: 2>&1; "  vssadmin exit=$LASTEXITCODE : $(($o|?{$_}) -join ' | ')"
} finally { sc.exe config VSS start= $(if($svc.StartMode -eq 'Manual'){'demand'}else{'auto'}) | Out-Null; "  restored StartMode=$((Get-CimInstance Win32_Service -Filter "Name='VSS'").StartMode)" }
}finally{
  foreach($l in 'T','U'){ if(Test-Path "$($l):\"){ Mine "$($l):" | %{ [void](Remove-Snap $_.ID) } } }
  foreach($l in 'T','U'){ $f="C:\aam_lab\vhd\aam_lab_$l.vhdx"; if(Test-Path $f){ Dp @("select vdisk file=$f","detach vdisk"); Remove-Item $f -Force } }
  "END state:"; Show-Vss; Test-Path T:\,U:\
}
