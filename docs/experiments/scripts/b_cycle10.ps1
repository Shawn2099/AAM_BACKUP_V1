# On E: itself: shadow storage growth per kind of write, then 10 create / backup+check / delete cycles.
. C:\aam_lab\scripts\lib.ps1
. C:\aam_lab\scripts\b_lib.ps1
$ErrorActionPreference='Continue'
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
