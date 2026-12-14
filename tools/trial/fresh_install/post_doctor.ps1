$ev = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim()
New-Item -ItemType Directory -Force "$ev\run2\post" | Out-Null
$aam='C:\Program Files\AAM Backup\aam.exe'
& $aam version *> "$ev\run2\post\version.txt"
& $aam doctor *> "$ev\run2\post\doctor.txt"
Get-Content "$ev\run2\post\doctor.txt" | ? { $_ -notmatch '^PASS' }
try { [Net.ServicePointManager]::ServerCertificateValidationCallback = { $true }; (Invoke-WebRequest https://localhost:8443/ -UseBasicParsing -MaximumRedirection 0 -ErrorAction Stop).StatusCode } catch { "https: " + $_.Exception.Message }
