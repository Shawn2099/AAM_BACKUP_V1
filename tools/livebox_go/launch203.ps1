param([string[]]$Lanes)
$map = @{ L00='L00_demo.toml'; L03='L03_spring_rollover.toml'; L02='L02_three_day_outage.toml'; L01b='L01b_ordinary_fortnight.toml' }
foreach ($l in $Lanes) {
  $kit = "C:\aam_labkit_203_$l"
  if (-not (Test-Path $kit)) { Copy-Item C:\aam_labkit_203 $kit -Recurse }
  $h = (Get-FileHash "$kit\aam.exe").Hash; "$l kit $kit aam.exe $h"
  & "$kit\aamsim.exe" validate "$kit\$($map[$l])" 2>&1 | Select-Object -Last 3
  $cmd = "powershell.exe -NoProfile -ExecutionPolicy Bypass -File $kit\box_lane_l20.ps1 -Kit $kit -Scenario $($map[$l])"
  $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = $kit }
  "$l launched rc=$($r.ReturnValue) pid=$($r.ProcessId)"
  Start-Sleep 20
}
