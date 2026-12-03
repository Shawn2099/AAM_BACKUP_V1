# E3: --track-renames cost over the share. 200 renamed files x 20 MB (4 GB) + 1000 unchanged 100 KB files + 3 decoy pairs (same size and mtime, different content).
. C:\aam_lab\scripts\flags_lib.ps1
$src='E:\aam_lab\e3\src'; $base='F:\aam_lab\e3\base'; $w='F:\aam_lab\e3\w'; $root="$Share\e3\w"
Reset-Dir 'E:\aam_lab\e3'; Reset-Dir 'F:\aam_lab\e3'
for($i=0;$i -lt 1000;$i++){ Blob "$src\bg\b$($i.ToString('0000')).dat" 0 1 ; $r=New-Object Random($i); $b=New-Object byte[] 102400; $r.NextBytes($b); [IO.File]::WriteAllBytes("$src\bg\b$($i.ToString('0000')).dat",$b) }
for($i=0;$i -lt 200;$i++){ Blob "$src\ren\r$($i.ToString('000')).bin" 20 (500+$i) }
# decoy pairs: X (will be deleted) and Y (new) have the same size and mtime, different content
[IO.Directory]::CreateDirectory("$src\decoy")|Out-Null
$t=[datetime]'2026-06-01 10:00:00'
for($k=0;$k -lt 3;$k++){ $b=New-Object byte[] 5000000; (New-Object Random(900+$k)).NextBytes($b); [IO.File]::WriteAllBytes("$src\decoy\x$k.bin",$b); (Get-Item "$src\decoy\x$k.bin").LastWriteTime=$t }
$a=NasArgs $src "$Share\e3\base\FY26-27" 'C:\aam_lab\out\log\e3_first.jsonl' -bk "$Share\e3\base\_versions\first"
$r=Run-Rc 'C:\aam_lab\out\log\e3_first.jsonl' $a; "first backup exit=$($r.exit) secs=$($r.secs)"
# day 2: 150 renamed in place, 50 moved to another folder; decoys: x deleted, y created with the same size+mtime but other content
for($i=0;$i -lt 150;$i++){ Rename-Item "$src\ren\r$($i.ToString('000')).bin" "n$($i.ToString('000')).bin" }
[IO.Directory]::CreateDirectory("$src\moved")|Out-Null
for($i=150;$i -lt 200;$i++){ Move-Item "$src\ren\r$($i.ToString('000')).bin" "$src\moved\m$($i.ToString('000')).bin" }
for($k=0;$k -lt 3;$k++){ Remove-Item "$src\decoy\x$k.bin"; $b=New-Object byte[] 5000000; (New-Object Random(950+$k)).NextBytes($b); [IO.File]::WriteAllBytes("$src\decoy\y$k.bin",$b); (Get-Item "$src\decoy\y$k.bin").LastWriteTime=$t }
foreach($v in 'hash','modtime','modtime,leaf','none'){
  "=== E3 variant track=$v [$(Now)]"
  Reset-Dir $w; robocopy "$base\FY26-27" "$w\FY26-27" /MIR /MT:16 /R:1 /W:1 /NFL /NDL /NJH /NJS /NP /COPY:DAT /DCOPY:T | Out-Null
  $tag=$v -replace ',','_'; $log="C:\aam_lab\out\log\e3_$tag.jsonl"
  $a=NasArgs $src "$root\FY26-27" $log -bk "$root\_versions\run1" -Track $v
  $r=Run-RcIO $log $a; $s=Sum-Log $log
  "exit=$($r.exit) secs=$($r.secs) processReadMB=$($r.readMB) processWriteMB=$($r.writeMB)  $(Fmt-Counts $s)"
  if($r.exit -ne 0){ "  stderr/out: $(($r.out -split "`n"|select -first 3) -join ' | ')"; "  errors: $($s.errors -join ' || ')" }
  $ver=@(Lsf "$root\_versions" 'ps'); "  _versions files=$($ver.Count) bytesMB=$([int](($ver|%{[int64]($_.Split('|')[1])}|measure -sum).Sum/1MB))"
  $chk=& $rc check $src "$root\FY26-27" --config C:\aam_lab\none.conf --combined C:\aam_lab\out\e3_chk_$tag.txt 2>&1 | select -last 1
  "  full check exit=$LASTEXITCODE  $chk  (diff lines: $(@(Get-Content C:\aam_lab\out\e3_chk_$tag.txt|?{$_ -notmatch '^='}).Count))"
  Get-Content C:\aam_lab\out\e3_chk_$tag.txt|?{$_ -notmatch '^='}|select -first 8|%{"    $_"}
}
"ALL DONE"
