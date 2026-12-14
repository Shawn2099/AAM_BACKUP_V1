# dash_shot.ps1 <tag> <path1> <path2> ...  -> PNG and page text of each path in <evidence>\run2\dash\<tag>_<n>.*
param([string]$Tag, [string]$PathList)
$Paths = $PathList -split ","
. C:\v2trial_stage\fresh_install\dash_lib.ps1
$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim()
$d = "$ev\run2\dash"; New-Item -ItemType Directory -Force $d | Out-Null
Browser-Start
try {
  "login: " + (Dash-Login)
  $i = 0
  foreach ($p in $Paths) { $i++; Set-Content "$d\${Tag}_$i.html" (Dash-Html $p) -Encoding utf8; Dash-Shot $p "$d\${Tag}_$i.png" }
} catch { "ERR: " + $_.Exception.Message + " @ " + $_.InvocationInfo.ScriptLineNumber } finally { Browser-Stop }
