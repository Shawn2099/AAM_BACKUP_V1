# Runs a lab script as SYSTEM through a temporary task aam_lab_<name>; output goes to C:\aam_lab\out\<name>.txt
param($script,$name,$arg='')
$tn="aam_lab_$name"
$cmd="/c powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File C:\aam_lab\scripts\$script $arg > C:\aam_lab\out\$name.txt 2>&1 & echo done > C:\aam_lab\out\$name.done"
Remove-Item C:\aam_lab\out\$name.done -ea 0
$a=New-ScheduledTaskAction -Execute cmd.exe -Argument $cmd
Register-ScheduledTask -TaskName $tn -Action $a -User SYSTEM -RunLevel Highest -Force | Out-Null
Start-ScheduledTask -TaskName $tn
"started $tn"
