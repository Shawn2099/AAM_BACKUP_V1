# Copy of tools/trial/check_versioning.ps1 that reads the NEW install key (C:\ProgramData\AAM\secrets.dpapi). Report only.
# REPORT-ONLY check of bucket object versioning (P121), run ON THE BOX. rclone 1.76's gcs backend cannot list
# noncurrent versions, so this mints an OAuth token in memory (RS256 JWT, CNG) from the old install's key (DPAPI,
# read-only, memory only) and calls the JSON API with GET only: buckets.get (versioning, lifecycle; may be refused
# for lack of storage.buckets.get) and objects.list?versions=true (noncurrent copies of objects under the prefix).
# Nothing is changed in the bucket. Nothing is written to disk.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Security
$b = [IO.File]::ReadAllBytes('C:\ProgramData\AAM\secrets.dpapi')
$pl = [Security.Cryptography.ProtectedData]::Unprotect($b, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
$s = [Text.Encoding]::UTF8.GetString($pl).TrimStart([char]0xFEFF) | ConvertFrom-Json
[Array]::Clear($pl, 0, $pl.Length)
$k = [string]$s.gcs_key_json | ConvertFrom-Json
$s = $null
function B64u([byte[]]$x) { [Convert]::ToBase64String($x).TrimEnd('=').Replace('+', '-').Replace('/', '_') }
$now = [int][double]::Parse((Get-Date -UFormat %s -Date ([DateTime]::UtcNow)))
$hdr = B64u ([Text.Encoding]::UTF8.GetBytes('{"alg":"RS256","typ":"JWT"}'))
$claim = @{ iss = $k.client_email; scope = 'https://www.googleapis.com/auth/devstorage.read_only'; aud = 'https://oauth2.googleapis.com/token'; iat = $now; exp = $now + 3000 } | ConvertTo-Json -Compress
$body = $hdr + '.' + (B64u ([Text.Encoding]::UTF8.GetBytes($claim)))
$pem = ($k.private_key -replace '-----[A-Z ]+-----', '' -replace '\s', '')
$cng = [Security.Cryptography.CngKey]::Import([Convert]::FromBase64String($pem), [Security.Cryptography.CngKeyBlobFormat]::Pkcs8PrivateBlob)
$rsa = New-Object Security.Cryptography.RSACng $cng
$sig = $rsa.SignData([Text.Encoding]::UTF8.GetBytes($body), [Security.Cryptography.HashAlgorithmName]::SHA256, [Security.Cryptography.RSASignaturePadding]::Pkcs1)
$jwt = $body + '.' + (B64u $sig)
$k = $null; $pem = $null
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$tok = (Invoke-RestMethod -Method Post -Uri 'https://oauth2.googleapis.com/token' -Body @{ grant_type = 'urn:ietf:params:oauth:grant-type:jwt-bearer'; assertion = $jwt }).access_token
$h = @{ Authorization = "Bearer $tok" }
$bk = 'aam-backup-demo-innovizta'
"== buckets.get (versioning, lifecycle)"
try { Invoke-RestMethod -Headers $h -Uri "https://storage.googleapis.com/storage/v1/b/${bk}?fields=versioning,lifecycle,softDeletePolicy,iamConfiguration" | ConvertTo-Json -Depth 8 }
catch { "refused: $($_.Exception.Message)" }
"== objects.list versions=true under v2trial/ (noncurrent copies have timeDeleted)"
try {
    $r = Invoke-RestMethod -Headers $h -Uri "https://storage.googleapis.com/storage/v1/b/$bk/o?versions=true&prefix=v2trial/&fields=items(name,generation,timeDeleted,size)&maxResults=1000"
    $items = @($r.items)
    "versions listed: $($items.Count); noncurrent (timeDeleted set): $(@($items | ? timeDeleted).Count)"
    $items | ? timeDeleted | Select -First 5 | Format-Table name, generation, timeDeleted, size -Auto | Out-String
} catch { "refused: $($_.Exception.Message)" }
