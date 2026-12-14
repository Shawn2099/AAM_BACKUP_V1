Get-Date -Format 'HH:mm:ss'
& 'C:\Program Files\AAM Backup\aam.exe' status
Get-Process rclone -ErrorAction SilentlyContinue | select Id | Out-String
