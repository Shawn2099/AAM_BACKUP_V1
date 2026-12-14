# E1/E2 fixture: 30,000 small files + 6 x 2 GB files, first full backup to the share (product NAS flags), then day-2 changes.
. C:\aam_lab\scripts\flags_lib.ps1
$src='E:\aam_lab\e1\src'; $base='F:\aam_lab\e1\base'
Reset-Dir 'E:\aam_lab\e1'; Reset-Dir 'F:\aam_lab\e1'; New-Item -ItemType Directory -Force $src | Out-Null
"[$(Now)] creating source"
function SmallBytes($i,$gen){ $r=New-Object Random(($i*31+$gen)); $n=2000+(($i*7919+$gen*13)%28000); $b=New-Object byte[] $n; $r.NextBytes($b); ,$b }
for($d=0;$d -lt 300;$d++){ $dir="$src\d$($d.ToString('000'))"; [IO.Directory]::CreateDirectory($dir)|Out-Null
  for($j=0;$j -lt 100;$j++){ $i=$d*100+$j; [IO.File]::WriteAllBytes("$dir\f$($i.ToString('00000')).dat",(SmallBytes $i 1)) } }
[IO.Directory]::CreateDirectory("$src\a_big")|Out-Null
$buf=New-Object byte[] (1MB)
for($k=1;$k -le 6;$k++){ $r=New-Object Random(1000+$k); $fs=[IO.File]::Create("$src\a_big\big$k.bin"); for($m=0;$m -lt 2048;$m++){ $r.NextBytes($buf); $fs.Write($buf,0,$buf.Length) }; $fs.Close() }
"[$(Now)] source ready: $((Get-ChildItem $src -Recurse -File|measure).Count) files"
Remove-Item C:\aam_lab\out\log\e1_first.jsonl -ea 0
$a=NasArgs $src "$Share\e1\base\FY26-27" 'C:\aam_lab\out\log\e1_first.jsonl' -bk "$Share\e1\base\_versions\first"
$r=Run-Rc 'C:\aam_lab\out\log\e1_first.jsonl' $a
"FIRST FULL BACKUP exit=$($r.exit) secs=$($r.secs)  $(Fmt-Counts (Sum-Log $r.log))"
# day-2 changes
"[$(Now)] day-2 changes"
$changed=New-Object Collections.ArrayList; $deleted=New-Object Collections.ArrayList; $renamed=New-Object Collections.ArrayList
for($i=0;$i -lt 30000;$i++){ $d=[int][math]::Floor($i/100); $rel="d$($d.ToString('000'))\f$($i.ToString('00000')).dat"; $p="$src\$rel"
  if($i%5 -lt 2){ [IO.File]::WriteAllBytes($p,(SmallBytes $i 2)); [void]$changed.Add($rel.Replace('\','/')) }
  elseif($i%100 -eq 2){ Remove-Item $p; [void]$deleted.Add($rel.Replace('\','/')) }
  elseif($i%300 -eq 3){ Rename-Item $p "f$($i.ToString('00000'))_r.dat"; [void]$renamed.Add($rel.Replace('\','/')) } }
$r=New-Object Random(77)
for($k=1;$k -le 6;$k++){ $p="$src\a_big\big$k.bin"; $fs=[IO.File]::Open($p,'Open','ReadWrite'); $r.NextBytes($buf); $fs.Write($buf,0,$buf.Length); $fs.Close(); (Get-Item $p).LastWriteTime=(Get-Date); [void]$changed.Add("a_big/big$k.bin") }
[IO.File]::WriteAllLines('C:\aam_lab\out\e1_changed.txt',[string[]]$changed); [IO.File]::WriteAllLines('C:\aam_lab\out\e1_deleted.txt',[string[]]$deleted); [IO.File]::WriteAllLines('C:\aam_lab\out\e1_renamed.txt',[string[]]$renamed)
"changed=$($changed.Count) (12000 small + 6 big) deleted=$($deleted.Count) renamed=$($renamed.Count)"
(Get-PSDrive E,F|%{ "$($_.Name): free GB $([int]($_.Free/1GB))" })
