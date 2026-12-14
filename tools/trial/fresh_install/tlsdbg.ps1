[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
[Net.ServicePointManager]::ServerCertificateValidationCallback = { $true }
for ($i=0;$i -lt 6;$i++) {
 try { $r = Invoke-WebRequest https://localhost:8443/login -UseBasicParsing; "ok $($r.StatusCode)" } catch { "err " + $_.Exception.Message }
 try { $r = Invoke-WebRequest https://localhost:8443/health -UseBasicParsing; "health ok $($r.StatusCode)" } catch { "health err " + $_.Exception.Message }
 Start-Sleep 1
}
