# Try the dashboard in a browser with made-up data. Nothing is backed up.
# Example: .\tools\ui_demo.ps1 -State d01_all_good
param(
    [string]$State = "d03_nas_failed",
    [int]$Port = 8477
)
$env:AAM_UI_DEMO = "127.0.0.1:$Port"
$env:AAM_UI_DEMO_STATE = $State
Push-Location (Join-Path $PSScriptRoot "..\v2")
try {
    go test -count=1 -timeout 0 -v ./internal/web/ -run '^TestUIDemoServer$'
}
finally {
    Pop-Location
    Remove-Item Env:AAM_UI_DEMO, Env:AAM_UI_DEMO_STATE
}
