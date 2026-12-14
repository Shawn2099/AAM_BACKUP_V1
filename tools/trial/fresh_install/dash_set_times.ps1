# Step 8: set the trial night times (cloud 21:45, NAS 21:46) in the real Settings form, logged in as Admin.
. C:\v2trial_stage\fresh_install\dash_lib.ps1
$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim(); $d = "$ev\run2\dash"
Browser-Start
try {
  [void](Dash-Login)
  Dash-Submit '/settings' 'select[name="cloud.schedule.hour"]' @{ 'cloud.schedule.hour' = '21'; 'cloud.schedule.minute' = '45'; 'nas.schedule.hour' = '21'; 'nas.schedule.minute' = '46' }
  $h = Dash-Html '/settings'; Set-Content "$d\settings_after_save.html" $h -Encoding utf8
  "cloud hour selected: " + (Js 'document.querySelector("[name=\"cloud.schedule.hour\"]").value + ":" + document.querySelector("[name=\"cloud.schedule.minute\"]").value')
  "nas selected: " + (Js 'document.querySelector("[name=\"nas.schedule.hour\"]").value + ":" + document.querySelector("[name=\"nas.schedule.minute\"]").value')
  Dash-Shot '/settings' "$d\settings_after_save.png"
  Dash-Shot '/' "$d\dashboard_after_times.png"
} catch { "ERR: " + $_.Exception.Message } finally { Browser-Stop }
& 'C:\Program Files\AAM Backup\aam.exe' status
