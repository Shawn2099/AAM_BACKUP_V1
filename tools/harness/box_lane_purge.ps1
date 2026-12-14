# Purges a harness lane on the trial box: `aamsim cleanup --purge <scenario>` (lab service, task, firewall
# rule, users, shares, the lane's folders under the lab, source and destination roots, and for a remote-NAS
# lane its own folder on the real share). Run it ON THE BOX, elevated, detached like box_lane_days.ps1:
#   $cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_L00e\box_lane_purge.ps1 -Kit C:\aam_labkit_L00e -Scenario L00e_demo_cut_remote.toml -NasSecretDpapi C:\ProgramData\AAM\secrets.dpapi'
#   Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = 'C:\aam_labkit_L00e' }
# A remote-NAS lane needs the share password to log on and remove its folder: -NasSecretDpapi reads it in
# memory into AAM_INT_NAS_PASSWORD (process environment only), as box_lane_days.ps1 does; never printed.
# The log goes to -Log (default <kit>\<scenario stem>_purge.log). It never touches C:\AAMBackup* or the
# AamBackup services.
param(
    [string]$Kit = 'C:\aam_labkit',
    [Parameter(Mandatory)] [string]$Scenario,
    [string]$NasSecretDpapi = '',
    [string]$NasSecretKey = 'nas_password',
    [string]$Log = ''
)
$ErrorActionPreference = 'Stop'
$sc = Join-Path $Kit $Scenario
if (-not $Log) { $Log = Join-Path $Kit ([IO.Path]::GetFileNameWithoutExtension($Scenario) + '_purge.log') }
function Note($m) { "$((Get-Date).ToString('yyyy-MM-dd HH:mm:ss')) $m" | Add-Content $Log }
Note "purge pid ${PID}: $sc"
if ($NasSecretDpapi) {
    try {
        Add-Type -AssemblyName System.Security
        $blob = [IO.File]::ReadAllBytes($NasSecretDpapi)
        $plain = [Security.Cryptography.ProtectedData]::Unprotect($blob, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)
        $obj = [Text.Encoding]::UTF8.GetString($plain).TrimStart([char]0xFEFF) | ConvertFrom-Json
        [Array]::Clear($plain, 0, $plain.Length)
        $pw = [string]$obj.$NasSecretKey
        Remove-Variable obj
        if (-not $pw) { Note "STOP: no '$NasSecretKey' in $NasSecretDpapi"; exit 1 }
        $env:AAM_INT_NAS_PASSWORD = $pw
        Remove-Variable pw
        Note "remote NAS password read into the process environment only"
    } catch { Note "STOP: cannot read $NasSecretDpapi : $($_.Exception.Message)"; exit 1 }
}
$out = "$Log.out"
$p = Start-Process -FilePath "$Kit\aamsim.exe" -ArgumentList @('cleanup', '--purge', $sc) -WorkingDirectory $Kit -NoNewWindow -PassThru `
    -RedirectStandardOutput $out -RedirectStandardError "$out.err"
$null = $p.Handle
$p.WaitForExit()
Note "aamsim cleanup --purge exit $($p.ExitCode)"
Get-Content $out, "$out.err" -ErrorAction SilentlyContinue | ForEach-Object { Note "  $_" }
Note "DONE"
