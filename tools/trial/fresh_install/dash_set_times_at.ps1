# Set the cloud and NAS backup times in the real Settings form (logged in as Admin), for near-schedule trial tests.
# Usage (on the box): dash_set_times_at.ps1 -CloudHour 21 -CloudMinute 45 -NasHour 9 -NasMinute 5
param([int]$CloudHour = 21, [int]$CloudMinute = 45, [int]$NasHour = 21, [int]$NasMinute = 46)
. C:\v2trial_stage\fresh_install\dash_lib.ps1
Browser-Start
try {
  [void](Dash-Login)
  Dash-Submit '/settings' 'select[name="cloud.schedule.hour"]' @{ 'cloud.schedule.hour' = ("{0:D2}" -f $CloudHour); 'cloud.schedule.minute' = ("{0:D2}" -f $CloudMinute); 'nas.schedule.hour' = ("{0:D2}" -f $NasHour); 'nas.schedule.minute' = ("{0:D2}" -f $NasMinute) }
  "cloud selected: " + (Js 'document.querySelector("[name=\"cloud.schedule.hour\"]").value + ":" + document.querySelector("[name=\"cloud.schedule.minute\"]").value')
  "nas selected: " + (Js 'document.querySelector("[name=\"nas.schedule.hour\"]").value + ":" + document.querySelector("[name=\"nas.schedule.minute\"]").value')
} catch { "ERR: " + $_.Exception.Message } finally { Browser-Stop }
& 'C:\Program Files\AAM Backup\aam.exe' status
