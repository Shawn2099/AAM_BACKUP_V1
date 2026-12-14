(Get-Service AamBackup).Status
Get-NetTCPConnection -LocalPort 8443 -State Listen | select LocalAddress,OwningProcess | Out-String
Get-Content C:\ProgramData\AAM\logs\aam-2026-12-14.jsonl -Tail 400 | Select-String -Pattern 'tls|handshake|web|dash' | select -Last 8 | % { $_.Line.Substring(0,[Math]::Min(300,$_.Line.Length)) }
