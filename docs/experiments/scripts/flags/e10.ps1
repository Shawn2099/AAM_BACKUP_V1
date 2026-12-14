# E10: --config NUL / empty config file / decoy rclone.conf in the SYSTEM profile.
. C:\aam_lab\scripts\flags_lib.ps1
Remove-Item Env:\RCLONE_CONFIG -ea 0
$conf='C:\Windows\System32\config\systemprofile\AppData\Roaming\rclone\rclone.conf'
"whoami=$(whoami) APPDATA=$env:APPDATA"
"conf exists before: $(Test-Path $conf)"
$src='E:\aam_lab\e10\src'; Reset-Dir 'E:\aam_lab\e10'; Reset-Dir 'F:\aam_lab\e10'; Blob "$src\a.bin" 5 1; [IO.File]::WriteAllText("$src\b.txt",'b')
# the rclone folder in the SYSTEM profile already existed (empty) and is left in place
[IO.File]::WriteAllText($conf,"[decoyremote]`r`ntype = local`r`n`r`n[aam_envtest]`r`ntype = alias`r`nremote = C:\aam_lab\NOT_THE_ENV_TARGET`r`n")
"--- rclone config file (default location), no flags:"; & $rc config file 2>&1
"--- listremotes, env AAM_ENVTEST is set (TYPE=local), no --config flag:"
$env:RCLONE_CONFIG_AAM_ENVTEST_TYPE='local'; $env:RCLONE_CONFIG_AAM_ENVTEST_CASE_INSENSITIVE='false'
& $rc listremotes 2>&1
"--- listremotes --config NUL:"; & $rc listremotes --config NUL 2>&1; "exit=$LASTEXITCODE"
"--- listremotes --config `"`" (empty string):"; & $rc listremotes --config '' 2>&1; "exit=$LASTEXITCODE"
$emp='C:\aam_lab\empty.conf'; Set-Content $emp -Value '' -Encoding ascii
"--- listremotes --config <empty file>:"; & $rc listremotes --config $emp 2>&1; "exit=$LASTEXITCODE"
"--- config file with --config NUL:"; & $rc config file --config NUL 2>&1
"--- use the env remote through the decoy: lsf aam_envtest:E:/aam_lab/e10/src"
"  no flag:"; & $rc lsf aam_envtest:E:/aam_lab/e10/src 2>&1 | %{ "    $_" }; "  exit=$LASTEXITCODE"
"  --config NUL:"; & $rc lsf aam_envtest:E:/aam_lab/e10/src --config NUL 2>&1 | %{ "    $_" }; "  exit=$LASTEXITCODE"
"--- decoy remote used: lsd decoyremote:E:/aam_lab/e10"
"  no flag:"; & $rc lsd decoyremote:E:/aam_lab/e10 2>&1|%{"    $_"}; "  exit=$LASTEXITCODE"
"  --config NUL:"; & $rc lsd decoyremote:E:/aam_lab/e10 --config NUL 2>&1|%{"    $_"}; "  exit=$LASTEXITCODE"
# product NAS command line with each variant
foreach($v in @(@('noflag',@()),@('NUL',@('--config','NUL')),@('emptystr',@('--config','')),@('emptyfile',@('--config',$emp)),@('NUL_cachedir',@('--config','NUL','--cache-dir','C:\aam_lab\cache')))){
  $d="F:\aam_lab\e10\d_$($v[0])"; $log="C:\aam_lab\out\log\e10_$($v[0]).jsonl"
  $a=NasArgs $src "$Share\e10\d_$($v[0])\FY26-27" $log -bk "$Share\e10\d_$($v[0])\_versions\r1" -Extra $v[1]
  $r=Run-Rc $log $a; $s=Sum-Log $log
  $logLines=@([IO.File]::ReadLines($log)).Count; $noise=@([IO.File]::ReadLines($log)|?{ $_ -match '"level":"(warning|error|notice)"' -and $_ -notmatch '"stats"' }|%{ ($_ -replace '^.*"msg":"','' ) -replace '".*$','' }|select -first 3)
  "PRODUCT ARGV with [$($v[1] -join ' ')]: exit=$($r.exit) secs=$($r.secs) logLines=$logLines  $(Fmt-Counts $s)  warn/notice/error msgs: $($noise -join ' || ')"
}
"conf exists after (SYSTEM profile): $(Test-Path $conf)  length=$((Get-Item $conf).Length)"
Remove-Item $conf -Force
"decoy removed: exists=$(Test-Path $conf) "
Remove-Item Env:\RCLONE_CONFIG_AAM_ENVTEST_TYPE,Env:\RCLONE_CONFIG_AAM_ENVTEST_CASE_INSENSITIVE -ea 0
"ALL DONE"
