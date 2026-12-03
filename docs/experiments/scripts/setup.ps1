# Creates the lab folders and the temporary loopback share. Run as Administrator.
New-Item -ItemType Directory -Force E:\aam_lab,F:\aam_lab,C:\aam_lab\bin,C:\aam_lab\out,C:\aam_lab\scripts | Out-Null
if (-not (Get-SmbShare aam_lab$ -ea 0)) { New-SmbShare -Name 'aam_lab$' -Path F:\aam_lab -FullAccess 'NT AUTHORITY\SYSTEM','BUILTIN\Administrators' | Out-Null }
Get-SmbShare aam_lab$ | ft Name,Path -auto | Out-String
