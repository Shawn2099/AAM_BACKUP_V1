# Dataset on E: for the snapshot reading tests: 3000 small files, 3 x 1 GB, long path, Malayalam names, files to be held.
. C:\aam_lab\scripts\lib.ps1
$src='E:\aam_lab\vss\src'; Reset-Dir $src
$rnd=New-Object Random 7
for($i=0;$i -lt 3000;$i++){ $b=New-Object byte[] ($rnd.Next(100,40000)); $rnd.NextBytes($b); $d="$src\many\d$($i%30)"; [IO.Directory]::CreateDirectory($d)|Out-Null; [IO.File]::WriteAllBytes("$d\f$i.bin",$b) }
$chunk=New-Object byte[] (16MB)
[IO.Directory]::CreateDirectory("$src\big")|Out-Null
1..3|%{ $f=[IO.File]::Create("$src\big\g$_.bin"); 1..64|%{ $rnd.NextBytes($chunk); $f.Write($chunk,0,$chunk.Length) }; $f.Close() }
$long='\\?\' + $src + '\long'; 1..8|%{ $long+='\'+('abcdefghij'*4)+$_ }; cmd /c "mkdir `"$long`" && echo deep> `"$long\deep file.txt`""
$ml=-join ([char[]](0x0D2E,0x0D32,0x0D2F,0x0D3E,0x0D33,0x0D02))
[IO.Directory]::CreateDirectory("$src\$ml")|Out-Null; [IO.File]::WriteAllText("$src\$ml\$ml report.txt",'malayalam')
foreach($n in 'excl.txt','range.dat','later_modified.txt','later_deleted.txt','denied.txt'){ Put "$src\held\$n" "snapshot-time content of $n" }
"long path length: $($long.Length+14)"
"size: $(& $rc size --json $src)"
