# E2: build a known change set, run the product sync, save log + truth (sets of paths). Counting rules are in e2_rules.ps1.
param([string[]]$Cases=@('nas_small','cloud_small','nas_large','cloud_large','nas_cut'))
. "$PSScriptRoot\lib.ps1"
$E2="$Lab\e2"
function Blob($p,$mb,$v){ [IO.Directory]::CreateDirectory((Split-Path $p))|Out-Null; $c=New-Object byte[] (1MB); for($i=0;$i -lt $c.Length;$i++){$c[$i]=$v}; $f=[IO.File]::Create($p); for($i=0;$i -lt $mb;$i++){$f.Write($c,0,$c.Length)}; $f.Close() }
function Payload($tag,$i,$len){ $s="$tag-$i-"+[guid]::NewGuid().ToString('N'); while($s.Length -lt $len){$s+=[guid]::NewGuid().ToString('N')}; $s.Substring(0,$len) }

function Run-Case($name,$flavor,$nDel,$nChg,$nNew,$nRen,$Unch,[switch]$Cut){
  $b="$E2\$name"; Reset-Dir $b; $src="$b\src"; $dst="$b\dest"; $main="$dst\FY26-27"; $ver="$dst\_versions"
  New-Item -ItemType Directory -Force $ver | Out-Null
  $dir={ param($i) "g$($i % 10)" }
  $del=@(); $chg=@(); $new=@(); $ren=@()
  for($i=0;$i -lt $nDel;$i++){ $r="$(& $dir $i)/d_$i.txt"; $del+=$r }
  for($i=0;$i -lt $nChg;$i++){ $r="$(& $dir $i)/c_$i.txt"; $chg+=$r }
  for($i=0;$i -lt $nRen;$i++){ $ren+=,@("$(& $dir $i)/r_$i.txt","renamed/r_$i`_new.txt") }
  for($i=0;$i -lt $nNew;$i++){ $new+="$(& $dir $i)/n_$i.txt" }
  if($Cut){
    foreach($r in $chg){ Blob "$src\$r" 20 1 }
    foreach($r in $del){ Put "$src\$r" (Payload 'del' $r 300) }
    foreach($p in $ren){ Put "$src\$($p[0])" (Payload 'ren' $p[0] 3000) }
  } else {
    foreach($r in $del+$chg){ Put "$src\$r" (Payload 'v1' $r 300) }
    foreach($p in $ren){ Put "$src\$($p[0])" (Payload 'ren' $p[0] 3000) }
  }
  for($i=0;$i -lt $Unch;$i++){ Put "$src\$(& $dir $i)/u_$i.txt" (Payload 'unch' $i 200) }
  $dstArg= if($flavor -eq 'cloud'){ $dst } else { $main }
  $script:seedStamp="s0"
  $seed=Invoke-Sync "e2_${name}_seed" $src $dstArg "$ver\s0" $flavor 1
  # the day's changes
  foreach($f in $del){ Remove-Item "$src\$f" }
  foreach($r in $chg){ if($Cut){ Blob "$src\$r" 20 2; (Get-Item "$src\$r").LastWriteTime=(Get-Date).AddSeconds(60) } else { Put "$src\$r" (Payload 'v2' $r 400) } }
  foreach($r in $new){ Put "$src\$r" (Payload 'new' $r 250) }
  foreach($p in $ren){ [IO.Directory]::CreateDirectory((Split-Path "$src\$($p[1])"))|Out-Null; Move-Item "$src\$($p[0])" "$src\$($p[1])" }
  @{D=$del;C=$chg;N=$new;R=($ren|%{ ,@($_[0],$_[1]) })} | ConvertTo-Json -Depth 4 | Set-Content "$Lab\logs\e2_$name.truth.json" -Encoding UTF8
  if($Cut){ $r=Invoke-Sync "e2_$name" $src $dstArg "$ver\s1" $flavor 1 '6s' '10M' } else { $r=Invoke-Sync "e2_$name" $src $dstArg "$ver\s1" $flavor 1 }
  "=== $name ($flavor) D=$nDel C=$nChg N=$nNew R=$nRen unchanged=$Unch cut=$([bool]$Cut): exit=$($r.Exit) secs=$($r.Secs)"
  "  args: $($r.Args)"
  "  seed exit=$($seed.Exit)"
  # state: which changed files in main differ from source (not copied)
  $notCopied=@(); foreach($cf in $chg){ $m= if($flavor -eq 'cloud'){"$dst\$cf"}else{"$main\$cf"}; if(-not (Test-Path $m) -or (Get-Item "$src\$cf").Length -ne (Get-Item $m).Length -or (Get-FileHash $m).Hash -ne (Get-FileHash "$src\$cf").Hash){ $notCopied+=$cf } }
  "  changed files whose destination copy differs from source after the run (queued, not copied): $($notCopied.Count)"
  $notCopied | ConvertTo-Json | Set-Content "$Lab\logs\e2_$name.notcopied.json" -Encoding UTF8
  "  stats: " + ((Final-Stats $r.Log) | ConvertTo-Json -Compress)
  $lines=Read-Log $r.Log
  "  msg histogram (level | msg-with-names-removed | objectType) :"
  $lines | ?{ -not $_.stats } | group { "$($_.level) | $(($_.msg -replace '\S*[\/]\S*','<path>') -replace '\d+','#') | $($_.objectType)" } | sort Count -desc | %{ "    {0,5}  {1}" -f $_.Count,$_.Name }
  $null=$r
}
foreach($c in $Cases){
  switch($c){
    'nas_small'   { Run-Case 'nas_small'   'nas'   5 5 5 2 20 | ?{ $_ -is [string] } }
    'cloud_small' { Run-Case 'cloud_small' 'cloud' 5 5 5 2 20 | ?{ $_ -is [string] } }
    'nas_large'   { Run-Case 'nas_large'   'nas'   300 200 100 20 200 | ?{ $_ -is [string] } }
    'cloud_large' { Run-Case 'cloud_large' 'cloud' 300 200 100 20 200 | ?{ $_ -is [string] } }
    'nas_cut'     { Run-Case 'nas_cut'     'nas'   10 12 3 2 10 -Cut | ?{ $_ -is [string] } }
    'cloud_cut'   { Run-Case 'cloud_cut'   'cloud' 10 12 3 2 10 -Cut | ?{ $_ -is [string] } }
  }
}

