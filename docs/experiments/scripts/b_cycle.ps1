# On E: itself: shadow storage growth per kind of write, then 10 create / backup+check / delete cycles.
. C:\aam_lab\scripts\lib.ps1
. C:\aam_lab\scripts\b_lib.ps1
$ErrorActionPreference='Continue'
$d='E:\aam_lab\grow'; Reset-Dir $d
$c=New-Object byte[] (1MB); $rnd=New-Object Random 5
function W($p,$mb,$mode){ $f=[IO.File]::Open($p,$mode,'Write','ReadWrite'); for($i=0;$i -lt $mb;$i++){ $rnd.NextBytes($c); $f.Write($c,0,$c.Length) }; $f.Flush($true); $f.Close() }
function U($label){ Start-Sleep 5; $t=(vssadmin list shadowstorage) -join "`n"; $m=[regex]::Matches($t,'(Used|Allocated|Maximum) Shadow Copy Storage space: ([^\r\n]+)'); "  $label : $(($m|%{$_.Groups[1].Value+'='+$_.Groups[2].Value}) -join '; ')" }
W "$d\over.bin" 2048 'Create'; W "$d\del.bin" 1024 'Create'
$free=(New-Object IO.DriveInfo 'E:').AvailableFreeSpace
$s=New-Snap; "create rv=$($s.rv) ms=$($s.ms)"; U 'just created'
W "$d\over.bin" 1024 'Open'; U 'after overwriting 1 GB in place'
W "$d\new.bin" 1024 'Create'; U 'after writing 1 GB new file'
Remove-Item "$d\del.bin"; U 'after deleting 1 GB file'
W "$d\new2.bin" 1024 'Create'; U 'after another 1 GB new file (may reuse the deleted blocks)'
[void](Remove-Snap $s.id); U 'after deleting the snapshot'
Reset-Dir $d
"##### 10 cycles"
$src='E:\aam_lab\vss\src'; $case='cycle'; Reset-Dir (PhysFor smb $case); $root=RootFor smb $case
for($k=1;$k -le 10;$k++){
  Set-Content "E:\aam_lab\vss\src\held\cycle.txt" "cycle $k $(Get-Date -Format o)"
  $t=Get-Date; $s=New-Snap; $cms=$s.ms
  if(-not $s.id){ "cycle $k create FAILED rv=$($s.rv)"; continue }
  $log="C:\aam_lab\out\log\cycle-$k.jsonl"; Remove-Item $log -ea 0
  $t1=Get-Date
  & $rc sync "$($s.dev)\aam_lab\vss\src" "$root\FY26-27" --max-delete 100 --max-duration 14366s --cutoff-mode SOFT --check-first --transfers 4 --track-renames --delete-after --create-empty-src-dirs --backup-dir "$root\_versions\run$k" --use-json-log --log-file $log --log-level INFO --retries 3 --retries-sleep 30s --low-level-retries 10 --timeout 5m --contimeout 60s --modify-window 2s --skip-links --exclude /.AAM_TARGET_MOUNTED --ignore-case-sync --checkers 4 2>$null
  $x=$LASTEXITCODE; $sync=((Get-Date)-$t1).TotalSeconds
  & $rc check "$($s.dev)\aam_lab\vss\src" "$root\FY26-27" --one-way --size-only --modify-window 2s --skip-links --exclude /.AAM_TARGET_MOUNTED --ignore-case-sync --checkers 4 2>$null
  $y=$LASTEXITCODE
  $t2=Get-Date; $del=Remove-Snap $s.id; $dms=[int]((Get-Date)-$t2).TotalMilliseconds
  "cycle $k create=${cms}ms sync_exit=$x sync=$([math]::Round($sync,1))s check_exit=$y delete=${dms}ms total=$([math]::Round(((Get-Date)-$t).TotalSeconds,1))s left=$(@(Get-WmiObject Win32_ShadowCopy).Count)"
}
Show-Vss
