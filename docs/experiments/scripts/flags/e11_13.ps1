# E11 (check with --max-duration) and E13 (check exit codes and --combined content).
. C:\aam_lab\scripts\flags_lib.ps1
function Chk($name,[string[]]$a){
  $comb="C:\aam_lab\out\e13_$name.txt"; Remove-Item $comb -ea 0; $log="C:\aam_lab\out\log\e13_$name.jsonl"; Remove-Item $log -ea 0
  $t=Get-Date; $ErrorActionPreference='Continue'; $o=& $rc check @a --combined $comb --use-json-log --log-file $log --log-level INFO --retries 1 --retries-sleep 1s 2>&1; $x=$LASTEXITCODE; $ErrorActionPreference='Stop'
  "[$name] exit=$x secs=$([math]::Round(((Get-Date)-$t).TotalSeconds,1))"
  "  combined: " + $(if(Test-Path $comb){ ((Get-Content $comb) -join ' ; ') } else { '(no file)' })
  $msgs=@([IO.File]::ReadLines($log)|?{ $_ -match '"level":"(error|warning|notice)"' -and $_ -notmatch '"stats"' }|%{ (($_ -replace '^.*"msg":"','') -replace '","(object|objectType|source|time)".*$','') -replace '"\}$','' }|select -first 6); $msgs|%{ "  log: $_" }
}
# ---- E13 small tree
$s='E:\aam_lab\e13\src'; $d='E:\aam_lab\e13\dst'; Reset-Dir 'E:\aam_lab\e13'; New-Item -ItemType Directory -Force $s,$d|Out-Null
foreach($n in 'same.txt','diffcontent.txt','diffsize.txt','onlysrc.txt','locked.txt'){ [IO.File]::WriteAllText("$s\$n","content of $n") }
foreach($n in 'same.txt','diffcontent.txt','locked.txt'){ Copy-Item "$s\$n" "$d\$n" -Force }
[IO.File]::WriteAllText("$d\diffcontent.txt","CONTENT OF diffcontent.txt".Substring(0,("content of diffcontent.txt").Length))  # same size, other bytes
(Get-Item "$d\diffcontent.txt").LastWriteTime=(Get-Item "$s\diffcontent.txt").LastWriteTime
[IO.File]::WriteAllText("$d\diffsize.txt",'short'); [IO.File]::WriteAllText("$d\onlydst.txt",'extra at destination')
"=== E13 differing + size-differing + only-src + only-dst (two-way, no flags)"; Chk 'twoway' @($s,$d)
"=== E13 same with --one-way"; Chk 'oneway' @($s,$d,'--one-way')
"=== E13 identical trees"; $d2='E:\aam_lab\e13\dst2'; New-Item -ItemType Directory -Force $d2|Out-Null; Copy-Item "$s\same.txt" $d2; Chk 'identical' @("$s\same.txt".Replace('\same.txt',''),$d2,'--include','same.txt')
"=== E13 missing file only (one-way)"; $d3='E:\aam_lab\e13\dst3'; New-Item -ItemType Directory -Force $d3|Out-Null; Copy-Item "$s\same.txt" $d3; Chk 'missing_only' @($s,$d3,'--one-way','--include','same.txt','--include','onlysrc.txt')
"=== E13 read error: source file exclusively locked while checking (byte-range)"
$h=[IO.File]::Open("$s\locked.txt",'Open','ReadWrite','None')
Chk 'readerr_lock' @($s,$d,'--one-way','--include','locked.txt','--include','same.txt'); $h.Close()
"=== E13 read error: ACL deny read on the source file"
icacls "$s\locked.txt" /deny '*S-1-1-0:(RD)' | Out-Null
Chk 'readerr_acl' @($s,$d,'--one-way','--include','locked.txt','--include','same.txt'); icacls "$s\locked.txt" /remove:d '*S-1-1-0' | Out-Null
"=== E13 destination folder missing"; Chk 'dst_missing' @($s,'E:\aam_lab\e13\nothere','--one-way')
# ---- E11 --max-duration on check
$b='E:\aam_lab\e11\src'; $bd='F:\aam_lab\e11\dst'; Reset-Dir 'E:\aam_lab\e11'; Reset-Dir 'F:\aam_lab\e11'
1..12|%{ Blob "$b\f$_.bin" 512 (700+$_) }   # 12 x 512 MB = 6 GB
robocopy $b $bd /MIR /MT:8 /NFL /NDL /NJH /NJS /NP /R:1 /W:1|Out-Null
"=== E11 six GB (12 x 512 MB), no limit"; Chk 'long_nolimit' @($b,"$Share\e11\dst")
"=== E11 --max-duration 15s"; Chk 'long_15s' @($b,"$Share\e11\dst",'--max-duration','15s')
"=== E11 --max-duration 15s --cutoff-mode HARD"; Chk 'long_15s_hard' @($b,"$Share\e11\dst",'--max-duration','15s','--cutoff-mode','HARD')
"=== E11 --max-duration 15s --cutoff-mode SOFT"; Chk 'long_15s_soft' @($b,"$Share\e11\dst",'--max-duration','15s','--cutoff-mode','SOFT')
"ALL DONE"
