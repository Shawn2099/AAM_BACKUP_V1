$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $root "v2")
try {
    & go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

    & go vet -tags livebox ./internal/livebox/ ./internal/app/
    if ($LASTEXITCODE -ne 0) { throw "go vet -tags livebox failed" }

    & go vet -tags sim ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet -tags sim failed" }

    & go test ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed" }

    # The harness (sim-tagged; plain test and vet skip it).
    & go test -tags sim ./internal/sim/... ./cmd/aamsim/...
    if ($LASTEXITCODE -ne 0) { throw "go test -tags sim failed" }

    if (Get-Command govulncheck -ErrorAction SilentlyContinue) {
        & govulncheck ./...
        if ($LASTEXITCODE -ne 0) { throw "govulncheck failed" }
    } else {
        "govulncheck not installed; skipped"
    }
} finally {
    Pop-Location
}
"CI checks passed."
