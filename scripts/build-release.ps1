#Requires -Version 5.1
param(
    [string]$Output = 'build/release',
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$BuildToolsVersion = '36.0.0',
    [string]$Keystore = '',
    [string]$KeyAlias = '',
    [switch]$MaintenanceEvidence
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$repository = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
. (Join-Path $PSScriptRoot 'release-apk.ps1')
$source = Get-ReleaseSourceState $repository
if ($source.Dirty) { throw 'A phone release requires a clean committed source tree.' }
$versions = Get-Content -LiteralPath (Join-Path $repository 'release/versions.json') -Raw | ConvertFrom-Json
$fingerprint = Get-ReleaseCertFingerprint $repository
$buildRoot = Join-Path $repository 'build'
$outputDirectory = if ([IO.Path]::IsPathRooted($Output)) {
    [IO.Path]::GetFullPath($Output)
} else {
    [IO.Path]::GetFullPath((Join-Path $repository $Output))
}
$outputDirectory = $outputDirectory.TrimEnd([IO.Path]::DirectorySeparatorChar)
if (-not $outputDirectory.StartsWith($buildRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
    throw 'A release output must be a directory beneath build/.'
}
for ($directory = $outputDirectory; $directory.Length -ge $buildRoot.Length; $directory = Split-Path -Parent $directory) {
    if ((Test-Path -LiteralPath $directory) -and
            (-not (Test-Path -LiteralPath $directory -PathType Container) -or
                ((Get-Item -LiteralPath $directory -Force).Attributes -band [IO.FileAttributes]::ReparsePoint))) {
        throw "Refusing to publish a release to redirected output: $directory"
    }
}

& (Join-Path $repository 'android-control/build.ps1') -SdkRoot $SdkRoot -JdkRoot $JdkRoot `
    -BuildToolsVersion $BuildToolsVersion -Keystore $Keystore -KeyAlias $KeyAlias -MaintenanceEvidence:$MaintenanceEvidence
if ($LASTEXITCODE -ne 0) { throw 'Android build failed.' }
$apkPath = Join-Path $repository 'android-control/build/control.apk'
$catalog = Get-ReleaseCatalog $repository
$finishedSource = Get-ReleaseSourceState $repository
if ($finishedSource.Dirty -or $finishedSource.Commit -cne $source.Commit) {
    throw 'Source changed during the phone release build.'
}
$goVersion = (& go env GOVERSION).Trim()
if ($LASTEXITCODE -ne 0 -or $goVersion -eq '') { throw 'go env GOVERSION failed.' }
$manifest = [ordered]@{
    format = 'mobile-use-vnext-release'
    version = 1
    release_version = [string]$versions.release_version
    contract_version = [int]$versions.contract_version
    maintenance_evidence = [bool]$MaintenanceEvidence
    source_commit = $source.Commit
    source_dirty = $false
    built_at = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    go_version = $goVersion
    go_experiment = 'jsonv2'
    build_target = [ordered]@{ goos = 'linux'; goarch = 'arm64'; cgo_enabled = $false }
    mcp = [ordered]@{
        sdk = 'github.com/modelcontextprotocol/go-sdk v1.8.0'
        protocol = '2026-07-28'
        supported_protocols = @('2026-07-28', '2025-11-25', '2025-06-18')
    }
    android = [ordered]@{
        package = 'com.mobileuse.vnext'
        version_name = [string]$versions.release_version
        version_code = [int]$versions.android_version_code
        signing_cert_sha256 = $fingerprint
    }
    tool_catalog = $catalog
    artifacts = @([ordered]@{
        name = 'control.apk'
        path = 'control.apk'
        sha256 = (Get-FileHash -LiteralPath $apkPath -Algorithm SHA256).Hash.ToLowerInvariant()
        bytes = (Get-Item -LiteralPath $apkPath).Length
    })
}

$outputParent = Split-Path -Parent $outputDirectory
$transactionId = [guid]::NewGuid().ToString('N')
$staging = Join-Path $outputParent ".release-stage-$transactionId"
$backup = Join-Path $outputParent ".release-previous-$transactionId"
New-Item -ItemType Directory -Path $staging -Force | Out-Null
$previousMoved = $false
$published = $false
$manifestPath = Join-Path $outputDirectory 'manifest.json'
try {
    Copy-Item -LiteralPath $apkPath -Destination (Join-Path $staging 'control.apk')
    $stagedManifest = Join-Path $staging 'manifest.json'
    Write-ReleaseJson $stagedManifest $manifest
    & (Join-Path $PSScriptRoot 'verify-manifest.ps1') -Manifest $stagedManifest -SdkRoot $SdkRoot `
        -JdkRoot $JdkRoot -BuildToolsVersion $BuildToolsVersion
    if ($LASTEXITCODE -ne 0) { throw 'The staged phone release did not pass verification.' }
    if (Test-Path -LiteralPath $outputDirectory -PathType Container) {
        [IO.Directory]::Move($outputDirectory, $backup)
        $previousMoved = $true
    }
    [IO.Directory]::Move($staging, $outputDirectory)
    $published = $true
} finally {
    if ($previousMoved -and -not $published) {
        [IO.Directory]::Move($backup, $outputDirectory)
    }
    foreach ($retiredPath in @($staging, $backup)) {
        if (Test-Path -LiteralPath $retiredPath -PathType Container) {
            try { [IO.Directory]::Delete($retiredPath, $true) }
            catch { Write-Warning "Previous release directory remains at $retiredPath." }
        }
    }
}
Write-Output ("release manifest: {0} release={1} contract={2} vc={3} source_commit={4} tool_catalog={5}/{6}" -f
    $manifestPath, $manifest.release_version, $manifest.contract_version, $manifest.android.version_code,
    $source.Commit, $catalog.count, $catalog.sha256)
