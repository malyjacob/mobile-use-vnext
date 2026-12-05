param(
    [int]$TimeoutMinutes = 15
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if ($TimeoutMinutes -lt 1) {
    throw "TimeoutMinutes must be at least 1"
}

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$env:GOEXPERIMENT = 'jsonv2'

Push-Location $repoRoot
try {
    # Enumerate every package and explicitly remove the engine package. The
    # engine is always verified by scripts/test-engine.ps1, which enforces the
    # coverage contract for the disjoint prefix groups; mixing it into this run would hide that
    # contract and turn one slow package into an opaque whole-suite timeout.
    $listing = & go list ./... 2>&1
    if ($LASTEXITCODE -ne 0) {
        $listing | Write-Host
        throw "go list failed with code $LASTEXITCODE"
    }
    $packages = @($listing |
        ForEach-Object { ($_ -replace "`r$", '').Trim() } |
        Where-Object { $_ -ne '' -and $_ -notmatch '/internal/engine$' })

    $engineLeftovers = @($packages | Where-Object { $_ -match '/internal/engine($|/)' })
    if ($engineLeftovers.Count -gt 0) {
        throw "engine package must not appear in the non-engine run: $($engineLeftovers -join ', ')"
    }
    if ($packages.Count -eq 0) {
        throw "no non-engine packages were listed"
    }
    Write-Host ("non-engine packages: {0} (internal/engine excluded; run scripts/test-engine.ps1 for it)" -f $packages.Count)

    & go test -count=1 -timeout "$($TimeoutMinutes)m" @packages
    $code = $LASTEXITCODE
    if ($code -ne 0) {
        exit $code
    }
    exit 0
}
finally {
    Pop-Location
}