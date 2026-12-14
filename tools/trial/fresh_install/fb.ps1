Get-ChildItem 'C:\Program Files\BraveSoftware','C:\Program Files (x86)\BraveSoftware','C:\Users\Administrator\AppData\Local\BraveSoftware' -Recurse -Filter brave.exe -ErrorAction SilentlyContinue | select -First 3 FullName | Out-String
Get-ChildItem 'C:\Program Files (x86)\Microsoft\Edge*','C:\Program Files\Google\Chrome*' -ErrorAction SilentlyContinue | select -First 3 FullName | Out-String
$PSVersionTable.PSVersion.ToString(); [Environment]::Version.ToString()
