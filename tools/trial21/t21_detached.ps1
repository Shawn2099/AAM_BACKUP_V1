# t21_detached.ps1 - start any trial21 script detached by hand (the scripts also detach themselves when they act).
#   t21_detached.ps1 -Script t08_cloud_timing.ps1 -ScriptArgs "-Action Run -Set set2 -Confirm"
# The child gets -Detached, so it does not detach twice. Read it with t21_status.ps1.
param([Parameter(Mandatory)][string]$Script, [string]$ScriptArgs = '')
. (Join-Path $PSScriptRoot 't21_lib.ps1')
Assert-T21Elevated
if ($Script -notmatch '^t\d\d[a-z0-9_]*\.ps1$') { throw 'Only tNN*.ps1 scripts of this folder.' }
$path = Join-Path $PSScriptRoot $Script
if (-not (Test-Path $path)) { throw "Missing $path" }
[void](Start-T21Detached -Path $path -ArgText ($ScriptArgs + ' -Detached'))
