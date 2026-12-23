#Requires -Version 7.0
param(
    [Parameter(Mandatory)] [ValidateSet('OnePlus','Redmi')] [string]$Device,
    [Parameter(Mandatory)] [string]$Serial,
    [int]$Port = 18881,
    [Parameter(Mandatory)] [string]$Output,
    [string]$Adb = 'D:\Android\Sdk\platform-tools\adb.exe'
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$repository = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
if ($Port -lt 1 -or $Port -gt 65535) { throw 'Invalid local port.' }
if ([string]::IsNullOrWhiteSpace($Output)) { throw 'Output path is required.' }
$forwards = @(& $Adb forward --list)
if ($LASTEXITCODE -ne 0) { throw 'Cannot verify ADB forwards.' }
$expected = '^' + [regex]::Escape($Serial) + '\s+tcp:' + $Port + '\s+tcp:18880$'
if (@($forwards | Where-Object { $_ -cmatch $expected }).Count -ne 1) {
    throw 'The selected local port is not forwarded to this device service.'
}
$rawManufacturer = (& $Adb -s $Serial shell getprop ro.product.manufacturer)
if ($LASTEXITCODE -ne 0 -or $null -eq $rawManufacturer) {
    throw 'Device identity does not match the selected credential.'
}
$manufacturer = ($rawManufacturer | Out-String).Trim()
if (($Device -eq 'OnePlus' -and $manufacturer -ine 'OnePlus') -or
        ($Device -eq 'Redmi' -and $manufacturer -inotmatch 'Xiaomi|Redmi')) {
    throw 'Device identity does not match the selected credential.'
}
$name = 'MOBILE_USE_TEST_TOKEN_' + $Device.ToUpperInvariant()
$token = [Environment]::GetEnvironmentVariable($name, 'User')
if ([string]::IsNullOrEmpty($token)) { $token = [Environment]::GetEnvironmentVariable($name, 'Process') }
if ([string]::IsNullOrEmpty($token)) { throw "Check the $name environment variable; do not paste its value." }
$previousExperiment = $env:GOEXPERIMENT
Push-Location $repository
try {
    $env:GOEXPERIMENT = 'jsonv2'
    $private = @{
        BaseURL    = "http://127.0.0.1:$Port"
        Token      = $token
        Output     = $Output
        Repository = $repository
    } | ConvertTo-Json -Compress
    $private | & go run ./scripts/log-export
    if ($LASTEXITCODE -ne 0) { throw 'Log export failed; inspect metadata before retrying.' }
} finally {
    $private = $null
    $token = $null
    $env:GOEXPERIMENT = $previousExperiment
    Pop-Location
}
