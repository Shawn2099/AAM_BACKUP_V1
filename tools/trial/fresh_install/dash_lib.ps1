# Dashboard helpers (PowerShell 5.1). .NET on Server 2016 cannot complete the TLS handshake with the dashboard,
# so everything goes through a headless Brave (Chrome DevTools Protocol): login (the page's own fetch, so the
# browser sends a normal Origin), page text, form posts, PNG screenshots. The password comes from DPAPI and is
# never printed.
Add-Type -AssemblyName System.Security
$script:Base = 'https://localhost:8443'
$script:Ws = $null; $script:Id = 0; $script:Proc = $null

function Cdp([string]$method, $params = @{}) {
  $script:Id++; $id = $script:Id
  $msg = @{ id = $id; method = $method; params = $params } | ConvertTo-Json -Depth 8 -Compress
  $b = [Text.Encoding]::UTF8.GetBytes($msg)
  [void]$script:Ws.SendAsync((New-Object ArraySegment[byte] (,$b)), 'Text', $true, [Threading.CancellationToken]::None).Wait()
  while ($true) {
    $buf = New-Object byte[] 65536; $ms = New-Object IO.MemoryStream
    do { $res = $script:Ws.ReceiveAsync((New-Object ArraySegment[byte] (,$buf)), [Threading.CancellationToken]::None).Result; $ms.Write($buf, 0, $res.Count) } until ($res.EndOfMessage)
    $o = [Text.Encoding]::UTF8.GetString($ms.ToArray()) | ConvertFrom-Json
    if ($o.id -eq $id) { return $o }
  }
}
function Browser-Start {
  $brave = 'C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe'
  $prof = "C:\v2trial_stage\brave_prof_$([guid]::NewGuid().ToString('N').Substring(0,6))"
  $script:Proc = Start-Process $brave -ArgumentList '--headless=new','--remote-debugging-port=9333',"--user-data-dir=$prof",'--ignore-certificate-errors','--window-size=1280,900','--hide-scrollbars',"$script:Base/login" -PassThru
  $tabs = $null
  for ($i = 0; $i -lt 30 -and -not $tabs; $i++) { Start-Sleep 1; try { $tabs = Invoke-RestMethod http://127.0.0.1:9333/json } catch {} }
  $t = @($tabs | ? type -eq 'page')[0]
  $script:Ws = New-Object Net.WebSockets.ClientWebSocket
  $script:Ws.ConnectAsync([Uri]$t.webSocketDebuggerUrl, [Threading.CancellationToken]::None).Wait()
  [void](Cdp 'Page.enable'); [void](Cdp 'Runtime.enable')
  Start-Sleep 3
}
function Browser-Stop {
  try { $script:Ws.Dispose() } catch {}
  Get-CimInstance Win32_Process -Filter "Name='brave.exe'" | ? { $_.CommandLine -like '*brave_prof_*' } | % { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
}
function Js([string]$expr) {
  $r = Cdp 'Runtime.evaluate' @{ expression = $expr; awaitPromise = $true; returnByValue = $true }
  if ($r.result.exceptionDetails) { throw ('js error: ' + $r.result.exceptionDetails.text) }
  return $r.result.result.value
}
function Dash-Nav([string]$path) { [void](Cdp 'Page.navigate' @{ url = "$script:Base$path" }); Start-Sleep 3 }
# The dashboard's content security policy blocks fetch(), so forms are filled and sent like a person would.
function Dash-Login {
  $pw = [Text.Encoding]::UTF8.GetString([Security.Cryptography.ProtectedData]::Unprotect([IO.File]::ReadAllBytes('C:\v2trial_stage\fresh_secrets\admin_password.dpapi'), $null, 'LocalMachine'))
  Dash-Nav '/login'
  $js = "(function(){var f=document.querySelector('form'); f.querySelector('[name=name]').value='Admin'; f.querySelector('[name=password]').value='$pw'; f.submit(); return 'submitted';})()"
  [void](Js $js); $pw = $null; $js = $null
  Start-Sleep 3
  "now at: " + (Js 'location.href')
}
function Dash-Html([string]$path) { Dash-Nav $path; Js 'document.documentElement.outerHTML' }
# Fill the form that contains the element matched by $selector (fields: name -> value) and submit it.
function Dash-Submit([string]$path, [string]$selector, [hashtable]$fields) {
  Dash-Nav $path
  $sets = ($fields.GetEnumerator() | % { 'var e=f.elements["' + $_.Key + '"]; if(e){e.value=' + ($_.Value | ConvertTo-Json -Compress) + ';}' }) -join ' '
  $r = Js "(function(){var el=document.querySelector('$selector'); if(!el) return 'NOT FOUND'; var f=el.closest('form')||el; $sets f.submit(); return 'submitted';})()"
  Start-Sleep 4
  "$r; now at: " + (Js 'location.href')
}
function Dash-Shot([string]$path, [string]$out) {
  Dash-Nav $path
  $lm = Cdp 'Page.getLayoutMetrics'
  $h = [Math]::Min([int]$lm.result.cssContentSize.height, 6000); if ($h -lt 600) { $h = 600 }
  $shot = Cdp 'Page.captureScreenshot' @{ format = 'png'; captureBeyondViewport = $true; clip = @{ x = 0; y = 0; width = 1280; height = $h; scale = 1 } }
  [IO.File]::WriteAllBytes($out, [Convert]::FromBase64String($shot.result.data))
  "shot $path -> $out"
}
