# E17: can rclone read ACL-denied files when SeBackupPrivilege is enabled in the launching process? (a) baseline (b) privilege enabled (c) from VSS snapshot (d) destination with SeRestorePrivilege.
. C:\aam_lab\scripts\flags_lib.ps1
Add-Type -TypeDefinition @'
using System; using System.Runtime.InteropServices;
public static class Priv {
  [StructLayout(LayoutKind.Sequential)] struct LUID { public uint Lo; public int Hi; }
  [StructLayout(LayoutKind.Sequential)] struct TP { public uint Count; public LUID Luid; public uint Attr; }
  [DllImport("advapi32.dll", SetLastError=true)] static extern bool OpenProcessToken(IntPtr p, uint acc, out IntPtr tok);
  [DllImport("advapi32.dll", SetLastError=true, CharSet=CharSet.Unicode)] static extern bool LookupPrivilegeValue(string sys, string name, out LUID l);
  [DllImport("advapi32.dll", SetLastError=true)] static extern bool AdjustTokenPrivileges(IntPtr tok, bool all, ref TP n, int len, IntPtr o, IntPtr r);
  [DllImport("kernel32.dll")] static extern IntPtr GetCurrentProcess();
  public static string Enable(string name){ IntPtr t; if(!OpenProcessToken(GetCurrentProcess(),0x28,out t)) return "OpenProcessToken failed "+Marshal.GetLastWin32Error();
    LUID l; if(!LookupPrivilegeValue(null,name,out l)) return "Lookup failed"; TP tp=new TP{Count=1,Luid=l,Attr=2};
    bool ok=AdjustTokenPrivileges(t,false,ref tp,0,IntPtr.Zero,IntPtr.Zero); return "AdjustTokenPrivileges "+name+" ok="+ok+" lasterr="+Marshal.GetLastWin32Error(); }
}
'@
function PrivState(){ (whoami /priv | ?{ $_ -match 'SeBackupPrivilege|SeRestorePrivilege' } | %{ ($_ -replace '\s{2,}',' | ') }) -join ' ;; ' }
function ResetAcl($d){ if(Test-Path $d){ cmd /c "icacls `"$d`" /reset /t /c /q >nul 2>&1" } }
$u='aamlab_u1'; $pw='Aam-Lab-17x!Zq'
if(-not (Get-WmiObject Win32_UserAccount -Filter "Name='$u' AND LocalAccount=True")){ net user $u $pw /add | Out-Null }
$base='E:\aam_lab\e17'; $src="$base\src"; $dbase='F:\aam_lab\e17'
ResetAcl $base; ResetAcl $dbase; Reset-Dir $base; Reset-Dir $dbase; New-Item -ItemType Directory -Force $src,"$src\denylist"|Out-Null
$content=@{ 'ordinary.txt'='ordinary file'; 'denyEveryone.txt'='deny read for Everyone'; 'denySystem.txt'='deny read for SYSTEM'; 'onlyUser.txt'='ACL grants only one local user'; 'denylist\inner1.txt'='inner file 1'; 'denylist\inner2.txt'='inner file 2' }
foreach($k in $content.Keys){ [IO.File]::WriteAllText("$src\$k",$content[$k]) }
icacls "$src\denyEveryone.txt" /deny '*S-1-1-0:(R)' | Out-Null
icacls "$src\denySystem.txt" /deny '*S-1-5-18:(R)' | Out-Null
icacls "$src\onlyUser.txt" /inheritance:r /grant "${u}:(R)" | Out-Null
icacls "$src\denylist" /deny '*S-1-1-0:(RD)' | Out-Null
"source ACLs:"; foreach($k in 'denyEveryone.txt','denySystem.txt','onlyUser.txt','denylist'){ "  $k : " + ((icacls "$src\$k" | select -first 4 | %{ $_.Trim() }|?{$_}) -join ' | ') }
function Md5s($s){ $m=[Security.Cryptography.MD5]::Create(); ([BitConverter]::ToString($m.ComputeHash([Text.Encoding]::UTF8.GetBytes($s)))).Replace('-','') }
function Errs($log){ [IO.File]::ReadLines($log)|?{ $_ -match '"level":"(error|critical)"' }|%{ $o=if($_ -match '"object":"([^"]*)"'){$Matches[1]}; $m=($_ -replace '^.*"msg":"','') -replace '","(object|objectType|source|time)".*$',''; "    ERR [$o] $($m.Substring(0,[math]::Min(170,$m.Length)))" }|select -first 10 }
function Trial($label,$srcPath,$dstPhys,$dstRoot,[bool]$aclList){
  Reset-Dir $dstPhys
  $log="C:\aam_lab\out\log\e17_$label.jsonl"; $a=NasArgs $srcPath "$dstRoot\FY26-27" $log -bk "$dstRoot\_versions\r1"
  $r=Run-Rc $log $a; $s=Sum-Log $log
  "--- [$label] priv state of this process: $(PrivState)"
  "    rclone exit=$($r.exit) secs=$($r.secs) $(Fmt-Counts $s)"; Errs $log
  foreach($k in 'ordinary.txt','denyEveryone.txt','denySystem.txt','onlyUser.txt','denylist\inner1.txt','denylist\inner2.txt'){
    $p="$dstPhys\FY26-27\$k"; $res=if(Test-Path -LiteralPath $p){ $h=(Get-FileHash $p -Algorithm MD5).Hash; "COPIED content_equal=$($h -eq (Md5s $content[$k]))" } else { 'NOT copied' }
    $acl=if($aclList -and (Test-Path -LiteralPath $p)){ ' dest ACL: '+((icacls $p|select -first 5|%{$_.Trim()}|?{$_ -and $_ -notmatch 'Successfully'}) -join ' | ') } else { '' }
    "    $k : $res$acl" }
}
"=== (a) BASELINE, live drive. whoami=$(whoami)"; whoami /priv | ?{ $_ -match 'Backup|Restore' }
Trial 'a_live' $src "$dbase\a" "$Share\e17\a" $true
"=== (b) SeBackupPrivilege + SeRestorePrivilege ENABLED in this process, live drive"
[Priv]::Enable('SeBackupPrivilege'); [Priv]::Enable('SeRestorePrivilege'); whoami /priv | ?{ $_ -match 'Backup|Restore' }
Trial 'b_live_priv' $src "$dbase\b" "$Share\e17\b" $true
# direct local destination path as well (no SMB in between)
Trial 'b_live_priv_localdst' $src "$dbase\b2" "$dbase\b2" $true
"=== (c) same with privilege, from a VSS snapshot of E:"
$sr=([wmiclass]'root\cimv2:Win32_ShadowCopy').Create('E:\','ClientAccessible'); $id=$sr.ShadowID; Add-Content 'C:\aam_lab\out\my_shadows.txt' "$id E:\ $(Get-Date -Format o)"
$dev=(Get-WmiObject Win32_ShadowCopy -Filter "ID='$id'").DeviceObject; "snapshot $id $dev"
Trial 'c_snap_priv' "$dev\aam_lab\e17\src" "$dbase\c" "$Share\e17\c" $true
(Get-WmiObject Win32_ShadowCopy -Filter "ID='$id'").Delete(); "deleted snapshot $id"
"=== (c0) snapshot WITHOUT enabled privilege cannot be tested in this process (already enabled); see (a) for the baseline on the live drive"
"=== (d) destination folder whose ACL denies write to SYSTEM (SeRestore + SeBackup enabled)"
foreach($mode in 'share','local'){
  $dd="$dbase\d_$mode"; Reset-Dir $dd; New-Item -ItemType Directory -Force "$dd\FY26-27"|Out-Null; icacls "$dd\FY26-27" /deny '*S-1-5-18:(OI)(CI)(WD,AD,WA,DC)' | Out-Null
  $root=if($mode -eq 'share'){ "$Share\e17\d_$mode" } else { $dd }
  $log="C:\aam_lab\out\log\e17_d_$mode.jsonl"; $r=Run-Rc $log (NasArgs "$src" "$root\FY26-27" $log -bk "$root\_versions\r1" -Extra @('--exclude','/denylist/**','--exclude','/deny*.txt','--exclude','/onlyUser.txt'))
  "--- [d_$mode] dest folder ACL: $((icacls "$dd\FY26-27"|select -first 4|%{$_.Trim()}|?{$_}) -join ' | ')"
  "    exit=$($r.exit) $(Fmt-Counts (Sum-Log $log))"; Errs $log
  "    ordinary.txt at dest: $(Test-Path "$dd\FY26-27\ordinary.txt")"
}
# cleanup of ACLs and user
foreach($d in $base,$dbase){ ResetAcl $d }
foreach($d in $base,$dbase){ cmd /c "icacls `"$d`" /reset /t /c /q >nul 2>&1" }
net user $u /delete | Out-Null
"ACL reset done; user $u removed: $(-not (Get-WmiObject Win32_UserAccount -Filter "Name='$u' AND LocalAccount=True"))"
"ALL DONE"
