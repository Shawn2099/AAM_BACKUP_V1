Get-Process | ? { $_.MainWindowTitle } | select Name,Id,SessionId,MainWindowTitle | ft -auto | Out-String -Width 200
