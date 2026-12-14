param(
    [Parameter(Mandatory = $true)][string]$File,
    [string]$Thumbprint = $env:AAM_SIGN_THUMBPRINT,
    [string]$TimestampURL = "http://timestamp.digicert.com"
)
$ErrorActionPreference = "Stop"
if (-not (Test-Path $File)) { throw "File not found: $File" }
if ([System.IO.Path]::GetFileName($File) -ieq "rclone.exe") {
    throw "rclone.exe must NOT be re-signed (use upstream pinned SHA256)"
}
$args = @("sign", "/fd", "sha256", "/tr", $TimestampURL, "/td", "sha256")
if ($Thumbprint) { $args += @("/sha1", $Thumbprint) } else { $args += "/a" }
$args += $File
& signtool.exe @args
if ($LASTEXITCODE -ne 0) { throw "signtool failed (exit $LASTEXITCODE)" }
"Signed $File"
