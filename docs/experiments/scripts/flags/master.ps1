# Runs all flag experiments one after the other (SYSTEM task). Each writes C:\aam_lab\out\<name>.txt and <name>.done
$jobs=@(
 @('e1','e1_run.ps1','a b c d fa fd e2a e2d'),
 @('e3','e3.ps1',''), @('e4','e4.ps1',''), @('e5','e5.ps1',''), @('e6','e6.ps1',''),
 @('e10','e10.ps1',''), @('e11_13','e11_13.ps1',''), @('e14','e14.ps1',''), @('e15x','e15x.ps1',''),
 @('e16','e16.ps1',''), @('e17','e17.ps1','') )
foreach($j in $jobs){
  $n=$j[0]; Remove-Item "C:\aam_lab\out\$n.done" -ea 0
  cmd /c "powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File C:\aam_lab\scripts\$($j[1]) $($j[2]) > C:\aam_lab\out\$n.txt 2>&1"
  'done' | Set-Content "C:\aam_lab\out\$n.done"
}
'all' | Set-Content C:\aam_lab\out\master.done


