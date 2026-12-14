# Builds the answers file for the 14-night trial ON THE BOX ONLY. The script has no secrets: copy it to the box and
# pipe the admin password over ssh stdin, so it is never in the repo, a command line or the dev PC's disk:
#   scp make_answers_on_box.ps1 <box>:C:/v2trial/
#   echo <password> | ssh <box> "powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File C:\v2trial\make_answers_on_box.ps1"
# It reads the old (moved-aside) install read-only: non-secret settings from config.toml, the GCS key and the
# NAS password from secrets.dpapi (DPAPI LocalMachine, decrypted in memory only). smtp_password is left out on
# purpose (set later with: aam set-secret smtp_password). The file goes into a folder only Administrators and
# SYSTEM can open; aam.exe deletes it as soon as it reads it.
$ErrorActionPreference='Stop'
$adminPw = [Console]::In.ReadLine()
if (-not $adminPw) { throw 'admin password expected on stdin' }
$d='C:\v2trial_secure'
New-Item -ItemType Directory -Force $d | Out-Null
icacls $d /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null
$old='C:\ProgramData\AAM_pre_v1_20261204'
$cfg = Get-Content "$old\config.toml" -Raw
function T1($k){ ([regex]::Match($cfg,"(?m)^\s*$k\s*=\s*'([^']*)'")).Groups[1].Value }
function TA($k){ @(([regex]::Match($cfg,"(?m)^\s*$k\s*=\s*\[([^\]]*)\]")).Groups[1].Value -split ',' | % { $_.Trim().Trim("'") } | ? { $_ }) }
Add-Type -AssemblyName System.Security
$blob=[IO.File]::ReadAllBytes("$old\secrets.dpapi")
$plain=[Security.Cryptography.ProtectedData]::Unprotect($blob,$null,[Security.Cryptography.DataProtectionScope]::LocalMachine)
$s=[Text.Encoding]::UTF8.GetString($plain).TrimStart([char]0xFEFF) | ConvertFrom-Json
[Array]::Clear($plain,0,$plain.Length)
$a=[ordered]@{
 firm_name='AAM Trial'
 source_mode='fy'
 source_path='E:\v2trial_source'
 cloud_bucket=(T1 'bucket')
 cloud_prefix='v2trial'
 smtp_username=(T1 'smtp_username')
 sender=(T1 'sender')
 alerts=@(TA 'alerts')
 reports=@(TA 'reports')
 gcs_key_json=[string]$s.gcs_key_json
 admin_password=$adminPw
 nas_path='\\DESKTOP-N7II2M6\aam_nas\v2trial'
 nas_username='DESKTOP-N7II2M6\aambackup'
 nas_password=[string]$s.nas_password
 nas_shutdown_after_backup=$false
}
$json=$a | ConvertTo-Json -Depth 4
[IO.File]::WriteAllText("$d\answers.json",$json,(New-Object Text.UTF8Encoding($false)))
$s=$null; $json=$null
"keys: " + (($a.Keys) -join ',')
"bucket empty? " + [string]::IsNullOrEmpty($a.cloud_bucket) + "; alerts=" + $a.alerts.Count + " reports=" + $a.reports.Count + "; nas_pw len>0: " + ($a.nas_password.Length -gt 0) + "; gcs len>0: " + ($a.gcs_key_json.Length -gt 0)
icacls $d
Get-Item "$d\answers.json" | Select Length
exit
