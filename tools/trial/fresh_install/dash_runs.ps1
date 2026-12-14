# Save the text of every run detail page (mode, files copied, verification) to <evidence>\run2\dash\run_<id>.txt and print it.
. C:\v2trial_stage\fresh_install\dash_lib.ps1
$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim(); $d = "$ev\run2\dash"
Browser-Start
try {
  [void](Dash-Login)
  $h = Dash-Html '/runs'
  $rids = [regex]::Matches($h, 'href="/runs/(\d+)"') | % { $_.Groups[1].Value } | select -Unique
  foreach ($rid in $rids) {
    Dash-Nav "/runs/$rid"
    $t = Js 'document.querySelector("main")?document.querySelector("main").innerText:document.body.innerText'
    Set-Content "$d\run_$rid.txt" $t -Encoding utf8
    "=== run $rid"; $t
    Dash-Shot "/runs/$rid" "$d\run_$rid.png" | Out-Null
  }
} catch { "ERR: " + $_.Exception.Message } finally { Browser-Stop }
