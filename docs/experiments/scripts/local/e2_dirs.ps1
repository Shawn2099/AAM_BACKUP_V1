# E2 extra: a deleted folder (3 files + empty subfolder) and an emptied folder, NAS flags. What does the log say?
. "$PSScriptRoot\lib.ps1"
$b="$Lab\e2\dirs"; Reset-Dir $b; $src="$b\src"; $main="$b\dest\FY26-27"; $ver="$b\dest\_versions"; New-Item -ItemType Directory -Force $ver|Out-Null
1..3|%{ Put "$src\gone\f$_.txt" "gone file $_ unique $([guid]::NewGuid())" }; New-Item -ItemType Directory -Force "$src\gone\emptysub"|Out-Null
Put "$src\keep\a.txt" 'a'; Put "$src\keep\b.txt" 'bee'
Invoke-Sync 'e2_dirs_seed' $src $main "$ver\s0" | Out-Null
Remove-Item "$src\gone" -Recurse; Remove-Item "$src\keep\b.txt"
$r=Invoke-Sync 'e2_dirs' $src $main "$ver\s1"
"exit=$($r.Exit)"; "stats: " + ((Final-Stats $r.Log)|ConvertTo-Json -Compress)
Read-Log $r.Log | ?{ -not $_.stats -and $_.msg -notmatch 'Set directory mod|checks|Transfer session' } | %{ "{0} | {1} | {2} | {3}" -f $_.level,$_.msg,$_.object,$_.objectType }
"main:"; Tree $main; "versions:"; Tree $ver
