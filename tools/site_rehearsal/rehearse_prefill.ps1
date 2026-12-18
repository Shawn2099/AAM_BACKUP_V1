# Site rehearsal (docs/ui/SITE_REHEARSAL_2026-12-14.md): runs the installer's /DUMPPREFILL in the P304/P305 scenarios
# (a normal, b Cloud Setup on another PC, b2 full path of the other PC, b3 renamed key, c only the key, d and d2 stale
# NAS values, e no files) on copies of a built kit, and prints each dump. Needs: a kit built with a PrefillTest
# installer in $R\out\AAM_Support_Kit_<Version>, "AAM Cloud values.txt" in $R\src (cloudsetup test
# TestRehearsalValuesFile with AAM_REHEARSAL_OUT=$R\src) and a NAS values file from the NAS file's /preview run.
param([string]$R = (Join-Path $env:TEMP "aam_reh"), [string]$Version = "2.1.2-reh", [Parameter(Mandatory = $true)][string]$NasValues)
$ErrorActionPreference = 'Stop'
$kit = Join-Path $R "out\AAM_Support_Kit_$Version"
$setup = "AAMBackupSetup-$Version.exe"
$cloud = Get-Content -Raw "$R\src\AAM Cloud values.txt"
$nas = Get-Content -Raw $NasValues
$key = @'
{
  "type": "service_account",
  "project_id": "sole-copy-abc123",
  "private_key_id": "0000000000000000000000000000000000000000",
  "private_key": "-----BEGIN PRIVATE KEY-----\nDUMMYDUMMYDUMMY\n-----END PRIVATE KEY-----\n",
  "client_email": "aam-backup@sole-copy-abc123.iam.gserviceaccount.com",
  "client_id": "000000000000000000000",
  "auth_uri": "https://accounts.google.com/o/oauth2/auth",
  "token_uri": "https://oauth2.googleapis.com/token"
}
'@
function W($p, $t) { [IO.File]::WriteAllText($p, $t, (New-Object Text.UTF8Encoding($false))) }
function NewKit($name) {
    $d = Join-Path $R "cases\$name"
    if (Test-Path $d) { Remove-Item -Recurse -Force $d }
    New-Item -ItemType Directory -Force (Split-Path $d) | Out-Null
    Copy-Item -Recurse $kit $d
    return $d
}
function Dump($d) {
    $out = Join-Path $d "dump.txt"
    $p = Start-Process -FilePath (Join-Path $d $setup) -ArgumentList "/DUMPPREFILL=`"$out`"" -PassThru
    if (-not $p.WaitForExit(60000)) { $p.Kill(); throw "timeout" }
    Get-Content $out
}
$cases = [ordered]@{}
# a: normal flow
$d = NewKit "a normal"; W "$d\AAM Cloud values.txt" $cloud; W "$d\sole-copy-aam-key.json" $key; W "$d\NAS\AAM NAS values.txt" $nas; $cases['a'] = $d
# b: Cloud Setup ran on another PC (the values file names the key by name; the kit is in another folder with spaces)
$d = NewKit "b other PC\Kit copy (2) on E"; W "$d\AAM Cloud values.txt" $cloud; W "$d\sole-copy-aam-key.json" $key; W "$d\NAS\AAM NAS values.txt" $nas; $cases['b'] = $d
# b2: the values file names the key with the full path of the other PC (hand edit or an older Cloud Setup)
$d = NewKit "b2 abs path"; W "$d\AAM Cloud values.txt" ($cloud -replace 'Cloud Key File: .*', 'Cloud Key File: C:\Users\support\Desktop\AAM_Support_Kit\sole-copy-aam-key.json'); W "$d\sole-copy-aam-key.json" $key; $cases['b2'] = $d
# b3: the values file names a key that is not there, but one *-aam-key.json is
$d = NewKit "b3 renamed key"; W "$d\AAM Cloud values.txt" ($cloud -replace 'Cloud Key File: .*', 'Cloud Key File: old-name-aam-key.json'); W "$d\sole-copy-2-aam-key.json" $key; $cases['b3'] = $d
# c: only the key JSON
$d = NewKit "c json only"; W "$d\sole-copy-aam-key.json" $key; $cases['c'] = $d
# d: stale NAS values in both places (an old file in the kit root from another client, the new one in NAS\)
$d = NewKit "d stale nas"; W "$d\AAM Cloud values.txt" $cloud; W "$d\sole-copy-aam-key.json" $key
W "$d\AAM NAS values.txt" "AAM NAS values (made 01-11-2026 10:00:00.00 on OLDCLIENT-NAS)`r`nNAS Path: \\OLDCLIENT-NAS\aam_backup`r`nNAS User: OLDCLIENT-NAS\aambackup`r`nNAS Turns On By Itself: No`r`nNAS Shuts Down After Backup: No`r`n"
(Get-Item "$d\AAM NAS values.txt").LastWriteTime = (Get-Date).AddDays(-40)
W "$d\NAS\AAM NAS values.txt" $nas; $cases['d'] = $d
# d2: stale NAS values in both places, the newer one is in the kit root
$d = NewKit "d2 stale nas in NAS"; W "$d\NAS\AAM NAS values.txt" "AAM NAS values (made 01-11-2026 10:00:00.00 on OLDCLIENT-NAS)`r`nNAS Path: \\OLDCLIENT-NAS\aam_backup`r`nNAS User: OLDCLIENT-NAS\aambackup`r`n"
(Get-Item "$d\NAS\AAM NAS values.txt").LastWriteTime = (Get-Date).AddDays(-40)
W "$d\AAM NAS values.txt" $nas; $cases['d2'] = $d
# e: no files at all
$d = NewKit "e none"; $cases['e'] = $d
foreach ($k in $cases.Keys) { "===== $k  ($($cases[$k]))"; Dump $cases[$k] }
