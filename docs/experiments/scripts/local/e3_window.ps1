# E3: same-size rewrites 0.5-2.5 s apart, with --modify-window 2s (product today) and without the flag. NAS flags, local NTFS to NTFS.
. "$PSScriptRoot\lib.ps1"
$gaps=@(0.5,1,1.5,2.5,1,0.5,2.5,1.5,1.5,0.5,1,2.5,2.5,1,1.5,0.5,1,2.5,0.5,1.5)
function Rand($n){ -join (1..$n|%{ '{0:x}' -f (Get-Random -Maximum 16) }) }
$out=@{}
foreach($mode in 'win2s','nowin'){
  $mw= if($mode -eq 'win2s'){'2s'}else{''}
  $b="$Lab\e3\$mode"; Reset-Dir $b; $src="$b\src"; $main="$b\dest\FY26-27"; $ver="$b\dest\_versions"; New-Item -ItemType Directory -Force $ver|Out-Null
  Put "$src\f.txt" (Rand 1000)
  1..20|%{ Put "$src\other\u$_.txt" (Rand 300) }
  $seed=Invoke-Sync "e3_${mode}_seed" $src $main "$ver\s0" 'nas' 1 '14366s' '' $mw
  "=== mode=$mode (--modify-window $(if($mw){$mw}else{'not given'}))  seed exit=$($seed.Exit)"
  "cycle | gap_s | src-vs-dest mtime delta_s | exit | f.txt copied (log) | hashes equal | other-file copies/moves | idle re-run transfers"
  $rows=@()
  for($i=1;$i -le 20;$i++){
    $gap=$gaps[$i-1]; Start-Sleep -Milliseconds ([int]($gap*1000))
    Put "$src\f.txt" (Rand 1000)
    $delta=[math]::Round(((Get-Item "$src\f.txt").LastWriteTimeUtc-(Get-Item "$main\f.txt").LastWriteTimeUtc).TotalSeconds,2)
    $r=Invoke-Sync "e3_${mode}_c$i" $src $main "$ver\c$i" 'nas' 1 '14366s' '' $mw
    $L=Read-Log $r.Log
    $copied=@($L|?{ $_.msg -like 'Copied*' -and $_.object -eq 'f.txt' }).Count -gt 0
    $others=@($L|?{ ($_.msg -like 'Copied*' -or $_.msg -like 'Moved*') -and $_.object -ne 'f.txt' -and $_.object }).Count
    $same=(Get-FileHash "$src\f.txt").Hash -eq (Get-FileHash "$main\f.txt").Hash
    # idle re-run: nothing changed; any transfer is a false re-copy
    $r2=Invoke-Sync "e3_${mode}_c${i}_idle" $src $main "$ver\c${i}i" 'nas' 1 '14366s' '' $mw
    $idle=(Final-Stats $r2.Log).transfers
    $rows+=[pscustomobject]@{cycle=$i;gap=$gap;delta=$delta;exit=$r.Exit;copied=$copied;same=$same;others=$others;idle=$idle}
    "{0,5} | {1,5} | {2,8} | {3} | {4} | {5} | {6} | {7}" -f $i,$gap,$delta,$r.Exit,$copied,$same,$others,$idle
  }
  "summary $mode : copied $(@($rows|?{$_.copied}).Count)/20 ; content equal after sync $(@($rows|?{$_.same}).Count)/20 ; cycles with other files touched $(@($rows|?{$_.others -gt 0}).Count) ; idle re-runs with any transfer $(@($rows|?{$_.idle -gt 0}).Count)"
  "per gap (copied/total): " + ((($rows|group gap|sort {[double]$_.Name})|%{ "$($_.Name)s=$(@($_.Group|?{$_.copied}).Count)/$($_.Count)" }) -join '  ')
}
