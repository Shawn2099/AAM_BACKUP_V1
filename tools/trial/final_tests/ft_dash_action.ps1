param([string]$Evid = 'C:\aam_trial_evidence\final_tests_20261214_1300', [string]$Tag = 'dash', [ValidateSet('view', 'close')][string]$Action = 'view', [string[]]$Runs = @())
. (Join-Path $PSScriptRoot 'ft_lib.ps1')
Add-Type -AssemblyName System.Security
Initialize-Evidence $Evid
$od = Join-Path $Evid 'dash'; New-Item -ItemType Directory -Force $od | Out-Null
$blob = [IO.File]::ReadAllBytes('C:\v2trial_stage\fresh_secrets\admin_password.dpapi')
$pw = [Text.Encoding]::UTF8.GetString([Security.Cryptography.ProtectedData]::Unprotect($blob, $null, [Security.Cryptography.DataProtectionScope]::LocalMachine)).Trim()
$psi = New-Object Diagnostics.ProcessStartInfo
$psi.FileName = $script:Python
$psi.Arguments = "-I `"$PSScriptRoot\ft_dash_action.py`" `"$od`" $Tag $Action " + ($Runs -join ' ')
$psi.UseShellExecute = $false; $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true; $psi.CreateNoWindow = $true
$psi.EnvironmentVariables['AAM_PW'] = $pw; $pw = $null
$p = [Diagnostics.Process]::Start($psi); $o = $p.StandardOutput.ReadToEnd(); $e = $p.StandardError.ReadToEnd(); $p.WaitForExit()
"exit $($p.ExitCode)`n$o`n$e"
